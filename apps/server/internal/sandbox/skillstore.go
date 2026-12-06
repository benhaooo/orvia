package sandbox

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// Skills follow the Agent Skills format (agentskills.io, used by Claude, Codex, skills.sh …): a folder with a
// SKILL.md whose YAML front matter gives a name and a description, plus scripts, references and assets. Admins
// install them from GitHub (owner/repo, a GitHub link or a skills.sh link) or as a zip; they are kept as tar.gz
// and written into the sandbox's /skills/<name> next to the built-in ones.

const (
	maxSkillSize = 20 << 20
	maxRepoSize  = 100 << 20
	maxSkills    = 50
	// maxUnpacked bounds a downloaded repository once unpacked.
	maxUnpacked = 512 << 20
)

// SkillInfo is a skill as the admin console and the agent editor show it.
type SkillInfo struct {
	ID          string     `json:"id,omitempty"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	License     string     `json:"license"`
	Source      string     `json:"source"`
	SourceURL   string     `json:"sourceUrl"`
	Path        string     `json:"path"`
	Ref         string     `json:"ref"`
	Size        int        `json:"size"`
	Files       int        `json:"files"`
	Enabled     bool       `json:"enabled"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
	// Profile is how people see it; nil until it is written.
	Profile *Profile `json:"profile"`
	// Agents that may use it, and (on the skill's own page) the runs that read it in the last 30 days.
	Agents int `json:"agents"`
	Uses   int `json:"uses"`
}

// Skills lists a tenant's installed skills, with how many agents may use each.
func (s *Service) Skills(ctx context.Context, tenantID string) ([]SkillInfo, error) {
	rows, err := s.q.TenantSkills(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]SkillInfo, len(rows))
	for i, r := range rows {
		out[i] = skillInfoOf(r)
	}
	agents, _ := s.q.ComputerAgents(ctx, tenantID)
	for i := range out {
		for _, a := range agents {
			if mayUse(a.Skills, out[i].Name) {
				out[i].Agents++
			}
		}
	}
	return out, nil
}

func skillInfoOf(r query.TenantSkillsRow) SkillInfo {
	t := r.UpdatedAt
	sk := SkillInfo{ID: r.ID, Name: r.Name, Description: r.Description, License: r.License, Source: r.Source,
		SourceURL: r.SourceUrl, Path: r.Path, Ref: r.Ref, Size: int(r.Size), Files: int(r.Files), Enabled: r.Enabled,
		UpdatedAt: &t}
	if len(r.Profile) > 0 {
		var p Profile
		if json.Unmarshal(r.Profile, &p) == nil {
			sk.Profile = &p
		}
	}
	return sk
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (s *Service) SetSkillEnabled(ctx context.Context, tenantID, id string, enabled bool) error {
	n, err := s.q.SetSkillEnabled(ctx, query.SetSkillEnabledParams{ID: id, TenantID: tenantID, Enabled: enabled})
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

func (s *Service) DeleteSkill(ctx context.Context, tenantID, id string) error {
	n, err := s.q.DeleteSkill(ctx, query.DeleteSkillParams{ID: id, TenantID: tenantID})
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

// Found is a skill found in a source, before it is installed.
type Found struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	License     string `json:"license"`
	Path        string `json:"path"`
	Files       int    `json:"files"`
	Size        int    `json:"size"`
	// Installed: the tenant already has a skill of this name (installing replaces it).
	Installed bool `json:"installed"`

	archive []byte
}

// PreviewSkills fetches a source and lists the skills in it.
func (s *Service) PreviewSkills(ctx context.Context, tenantID, source string) ([]Found, error) {
	src, err := ParseSource(source)
	if err != nil {
		return nil, err
	}
	found, _, err := s.fetch(ctx, src)
	if err != nil {
		return nil, err
	}
	return s.mark(ctx, tenantID, found)
}

func (s *Service) mark(ctx context.Context, tenantID string, found []Found) ([]Found, error) {
	rows, err := s.q.TenantSkills(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, r := range rows {
		have[r.Name] = true
	}
	for i := range found {
		found[i].Installed = have[found[i].Name]
	}
	return found, nil
}

// Install fetches a source and installs the named skills from it (all of them when names is empty).
func (s *Service) Install(ctx context.Context, tenantID, userID, source string, names []string) ([]Found, error) {
	src, err := ParseSource(source)
	if err != nil {
		return nil, err
	}
	found, ref, err := s.fetch(ctx, src)
	if err != nil {
		return nil, err
	}
	return s.save(ctx, tenantID, userID, "github", src.Display, ref, pick(found, names))
}

// InstallZip installs every skill in an uploaded zip.
func (s *Service) InstallZip(ctx context.Context, tenantID, userID, filename string, data []byte) ([]Found, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, apperr.Invalidf("不是有效的 zip 文件")
	}
	files := map[string][]byte{}
	total := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
			continue
		}
		name, ok := cleanPath(f.Name)
		if !ok || strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxSkillSize+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		if total += len(b); total > maxRepoSize || len(b) > maxSkillSize {
			return nil, apperr.Invalidf("压缩包太大")
		}
		files[name] = b
	}
	found, err := findSkills(files, "", "")
	if err != nil {
		return nil, err
	}
	return s.save(ctx, tenantID, userID, "upload", filename, "", found)
}

// Update fetches an installed skill again from where it came from.
func (s *Service) Update(ctx context.Context, tenantID, userID, id string) ([]Found, error) {
	row, err := s.q.SkillSource(ctx, query.SkillSourceParams{ID: id, TenantID: tenantID})
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if row.Source != "github" {
		return nil, apperr.Invalidf("上传的技能没有来源可以更新，请重新上传")
	}
	src, err := ParseSource(row.SourceUrl)
	if err != nil {
		return nil, err
	}
	found, ref, err := s.fetch(ctx, src)
	if err != nil {
		return nil, err
	}
	var hit []Found
	for _, f := range found {
		if f.Name == row.Name {
			hit = append(hit, f)
		}
	}
	if len(hit) == 0 {
		return nil, apperr.Invalidf("来源里已经找不到技能「%s」", row.Name)
	}
	return s.save(ctx, tenantID, userID, "github", src.Display, ref, hit[:1])
}

func pick(found []Found, names []string) []Found {
	if len(names) == 0 {
		return found
	}
	var out []Found
	for _, f := range found {
		if contains(names, f.Name) {
			out = append(out, f)
		}
	}
	return out
}

func (s *Service) save(ctx context.Context, tenantID, userID, source, sourceURL, ref string, found []Found) ([]Found, error) {
	if len(found) == 0 {
		return nil, apperr.Invalidf("没有找到要安装的技能")
	}
	// The skills and the jobs that write their profiles are saved together: none is left without one.
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		names := make([]string, len(found))
		for i, f := range found {
			if _, err := q.UpsertSkill(ctx, query.UpsertSkillParams{TenantID: tenantID, Name: f.Name, Description: f.Description,
				License: f.License, Source: source, SourceUrl: sourceURL, Path: f.Path, Ref: ref, Archive: f.archive,
				Size: int32(f.Size), Files: int32(f.Files), CreatedBy: nilIfEmpty(userID)}); err != nil {
				return err
			}
			names[i] = f.Name
		}
		return s.queueProfiles(ctx, tx, tenantID, names)
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// Source is where skills come from on GitHub.
type Source struct {
	Owner, Repo, Ref string
	// Path limits the search to a folder of the repo; Skill to one skill (a skills.sh link names one).
	Path, Skill string
	// Display is how the source is stored and shown: owner/repo[/path], or the link that was given.
	Display string
}

var (
	ghOwner    = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	ghPart     = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	skillNameR = regexp.MustCompile(`[^a-z0-9._-]+`)
)

// ParseSource reads owner/repo[/path], a GitHub link (…/tree/<ref>/<path>), or a skills.sh link
// (skills.sh/<owner>/<repo>/<skill>).
func ParseSource(raw string) (Source, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://"), "/")
	s = strings.TrimSuffix(s, ".git")
	s = strings.TrimPrefix(s, "www.")
	invalid := apperr.Invalidf("看不懂这个来源：填 owner/repo、GitHub 链接或 skills.sh 链接")
	var src Source
	switch {
	case strings.HasPrefix(s, "skills.sh/"):
		parts := strings.Split(strings.TrimPrefix(s, "skills.sh/"), "/")
		if len(parts) < 2 {
			return src, invalid
		}
		src.Owner, src.Repo = parts[0], parts[1]
		if len(parts) > 2 {
			src.Skill = parts[2]
		}
	case strings.HasPrefix(s, "github.com/"):
		parts := strings.Split(strings.TrimPrefix(s, "github.com/"), "/")
		if len(parts) < 2 {
			return src, invalid
		}
		src.Owner, src.Repo = parts[0], parts[1]
		if len(parts) > 3 && (parts[2] == "tree" || parts[2] == "blob") {
			src.Ref = parts[3]
			src.Path = strings.Join(parts[4:], "/")
			src.Path = strings.TrimSuffix(src.Path, "/SKILL.md")
			if src.Path == "SKILL.md" {
				src.Path = ""
			}
		}
	default:
		if strings.Contains(s, "://") || strings.HasPrefix(s, "/") {
			return src, invalid
		}
		parts := strings.Split(s, "/")
		if len(parts) < 2 {
			return src, invalid
		}
		src.Owner, src.Repo = parts[0], parts[1]
		src.Path = strings.Join(parts[2:], "/")
	}
	if !ghOwner.MatchString(src.Owner) || !ghPart.MatchString(src.Repo) || (src.Ref != "" && !ghPart.MatchString(src.Ref)) {
		return src, invalid
	}
	if p, ok := cleanPath(src.Path); ok || src.Path == "" {
		src.Path = p
	} else {
		return src, invalid
	}
	src.Display = src.Owner + "/" + src.Repo
	if src.Path != "" {
		src.Display += "/" + src.Path
	}
	if strings.HasPrefix(s, "skills.sh/") || src.Ref != "" {
		src.Display = "https://" + s
	}
	return src, nil
}

var github = &http.Client{Timeout: 2 * time.Minute}

// fetch downloads the repo and finds its skills; ref is the commit it was taken at.
func (s *Service) fetch(ctx context.Context, src Source) ([]Found, string, error) {
	// codeload serves the same archive as the API's tarball endpoint without the API's hourly limit for clients
	// without a token (60 an hour per address).
	ref := "HEAD"
	if src.Ref != "" {
		parts := strings.Split(src.Ref, "/")
		for i, p := range parts {
			parts[i] = url.PathEscape(p)
		}
		ref = strings.Join(parts, "/")
	}
	u := fmt.Sprintf("https://codeload.github.com/%s/%s/tar.gz/%s", url.PathEscape(src.Owner), url.PathEscape(src.Repo), ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "orvia-skills")
	res, err := github.Do(req)
	if err != nil {
		return nil, "", apperr.Invalidf("下载失败：%v", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, "", apperr.Invalidf("找不到仓库 %s/%s（私有仓库暂不支持）", src.Owner, src.Repo)
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		return nil, "", apperr.Invalidf("GitHub 暂时拒绝下载（可能是访问频率限制），稍后再试")
	case res.StatusCode >= 300:
		return nil, "", apperr.Invalidf("下载失败：GitHub 返回 %d", res.StatusCode)
	}
	gz, err := gzip.NewReader(io.LimitReader(res.Body, maxRepoSize))
	if err != nil {
		return nil, "", apperr.Invalidf("下载的内容不是压缩包")
	}
	defer gz.Close()
	// Bounded after unpacking too: files skipped below are still unpacked, and a small archive can hold a lot.
	tr := tar.NewReader(io.LimitReader(gz, maxUnpacked))
	files := map[string][]byte{}
	ref = ""
	total := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, "", apperr.Invalidf("仓库太大或下载中断")
		}
		// GitHub puts the commit in a global header, then entries are <repo>-<ref>/…
		if h.Typeflag == tar.TypeXGlobalHeader {
			if c := h.PAXRecords["comment"]; c != "" {
				ref = c
			}
			continue
		}
		top, rest, _ := strings.Cut(h.Name, "/")
		if ref == "" {
			ref = top[strings.LastIndex(top, "-")+1:]
		}
		if h.Typeflag != tar.TypeReg || rest == "" {
			continue
		}
		name, ok := cleanPath(rest)
		// Outside the asked folder only the repository's license file is kept (for skills without their own).
		if !ok || (src.Path != "" && name != src.Path && !strings.HasPrefix(name, src.Path+"/") && !contains(licenseFiles, name)) {
			continue
		}
		if h.Size > maxSkillSize {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return nil, "", err
		}
		if total += len(b); total > maxRepoSize {
			return nil, "", apperr.Invalidf("仓库太大")
		}
		files[name] = b
	}
	found, err := findSkills(files, src.Path, src.Skill)
	return found, ref, err
}

// cleanPath keeps relative paths inside the archive.
func cleanPath(p string) (string, bool) {
	p = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(p, "\\", "/")), "/")
	if p == "" || p == "." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

// findSkills turns every folder with a SKILL.md into a skill archive.
func findSkills(files map[string][]byte, under, only string) ([]Found, error) {
	var dirs []string
	for name := range files {
		if path.Base(name) == "SKILL.md" {
			dirs = append(dirs, path.Dir(name))
		}
	}
	sort.Strings(dirs)
	var out []Found
	seen := map[string]bool{}
	for _, dir := range dirs {
		if dir == "." {
			dir = ""
		}
		if under != "" && dir != under && !strings.HasPrefix(dir, under+"/") {
			continue
		}
		meta := frontMatter(files[path.Join(dir, "SKILL.md")])
		name := skillName(meta.Name, dir, under)
		if name == "" || seen[name] || (only != "" && name != only && path.Base(dir) != only) {
			continue
		}
		archive, n, size, err := tarDir(files, dir)
		if err != nil {
			return nil, err
		}
		if size > maxSkillSize {
			return nil, apperr.Invalidf("技能「%s」超过 %d MB", name, maxSkillSize>>20)
		}
		seen[name] = true
		lic := licenseOf(meta.License, files, dir)
		out = append(out, Found{Name: name, Description: meta.Description, License: lic, Path: dir, Files: n, Size: size, archive: archive})
	}
	if len(out) == 0 {
		return nil, apperr.Invalidf("没有找到技能：技能是一个带 SKILL.md 的文件夹")
	}
	if len(out) > maxSkills {
		return nil, apperr.Invalidf("一次找到 %d 个技能，太多了：请指定仓库里的某个文件夹", len(out))
	}
	return out, nil
}

// licenseFiles are the names a license file goes by.
var licenseFiles = []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "LICENCE", "LICENCE.txt", "COPYING"}

// licenseOf names a skill's license. SKILL.md often says only "see LICENSE.txt", or nothing; then the license
// file in the skill's folder decides, or, when the folder has none, the repository's.
func licenseOf(declared string, files map[string][]byte, dir string) string {
	low := strings.ToLower(declared)
	if declared != "" && !strings.Contains(low, "license.") && !strings.Contains(low, "licence.") &&
		!strings.Contains(low, "license file") && !strings.Contains(low, "complete terms") {
		return declared
	}
	for _, d := range []string{dir, ""} {
		for _, f := range licenseFiles {
			data, ok := files[path.Join(d, f)]
			if !ok {
				continue
			}
			if id := spdxOf(data); id != "" {
				return id
			}
			// A license file we cannot name (often proprietary terms): keep what SKILL.md says.
			if declared == "" {
				return "见 " + f
			}
			return declared
		}
		if d == "" {
			break
		}
	}
	return declared
}

// spdxOf recognizes the common open-source licenses by their text.
func spdxOf(data []byte) string {
	head := strings.ToLower(string(data[:min(len(data), 2000)]))
	switch {
	case strings.Contains(head, "apache license") && strings.Contains(head, "version 2.0"):
		return "Apache-2.0"
	case strings.Contains(head, "mit license") || strings.Contains(head, "permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(head, "isc license"):
		return "ISC"
	case strings.Contains(head, "mozilla public license"):
		return "MPL-2.0"
	case strings.Contains(head, "this is free and unencumbered software"):
		return "Unlicense"
	case strings.Contains(head, "creative commons attribution 4.0"):
		return "CC-BY-4.0"
	case strings.Contains(head, "redistribution and use in source and binary forms"):
		return "BSD"
	case strings.Contains(head, "gnu affero general public license"):
		return "AGPL"
	case strings.Contains(head, "gnu general public license"):
		return "GPL"
	}
	return ""
}

type skillMeta struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	License     string `yaml:"license"`
}

// frontMatter reads the YAML between the leading --- lines of a SKILL.md.
func frontMatter(md []byte) skillMeta {
	var m skillMeta
	text := strings.ReplaceAll(string(md), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return m
	}
	head, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		return m
	}
	if yaml.Unmarshal([]byte(head), &m) != nil {
		// Some skills write descriptions YAML cannot parse (a bare "key: value" inside); read the lines plainly.
		for _, line := range strings.Split(head, "\n") {
			k, v, _ := strings.Cut(line, ":")
			v = strings.Trim(strings.TrimSpace(v), `"'`)
			switch strings.TrimSpace(k) {
			case "name":
				m.Name = v
			case "description":
				m.Description = v
			case "license":
				m.License = v
			}
		}
	}
	m.Description = strings.Join(strings.Fields(m.Description), " ")
	m.License = strings.TrimSpace(m.License)
	return m
}

// skillName is the skill's folder name under /skills: its declared name, else its folder's, made safe.
func skillName(declared, dir, under string) string {
	n := strings.ToLower(strings.TrimSpace(declared))
	if n == "" {
		n = strings.ToLower(path.Base(dir))
		if dir == "" || dir == under {
			n = strings.ToLower(path.Base(under))
		}
	}
	n = strings.Trim(skillNameR.ReplaceAllString(strings.ReplaceAll(n, " ", "-"), "-"), "-.")
	if len(n) > 64 {
		n = n[:64]
	}
	return n
}

// tarDir packs a folder of the archive, its paths relative to the folder.
func tarDir(files map[string][]byte, dir string) ([]byte, int, int, error) {
	var names []string
	for name := range files {
		if dir == "" || strings.HasPrefix(name, dir+"/") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	size := 0
	for _, name := range names {
		rel := strings.TrimPrefix(strings.TrimPrefix(name, dir), "/")
		data := files[name]
		mode := int64(0o644)
		if strings.HasSuffix(rel, ".sh") || strings.HasSuffix(rel, ".py") {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: rel, Mode: mode, Size: int64(len(data)), ModTime: time.Unix(0, 0)}); err != nil {
			return nil, 0, 0, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, 0, 0, err
		}
		size += len(data)
	}
	if err := tw.Close(); err != nil {
		return nil, 0, 0, err
	}
	if err := gz.Close(); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), len(names), size, nil
}
