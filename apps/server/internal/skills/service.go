// Package skills 管理技能：安装、更新、名片、推荐清单，以及哪些智能体能用哪些技能。
// 沙箱（sandbox）从这里取智能体能用的技能，写进 /skills。
package skills

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

const (
	maxSkillSize = 20 << 20
	maxRepoSize  = 100 << 20
	maxSkills    = 50
	maxUnpacked  = 512 << 20
)

type Service struct {
	pool *db.Pool
	q    *query.Queries
	// complete 用默认模型完成一次问答，用来写名片。
	complete func(ctx context.Context, system, prompt string) (string, error)

	Jobs Jobs
}

func New(pool *db.Pool, complete func(ctx context.Context, system, prompt string) (string, error)) *Service {
	return &Service{pool: pool, q: query.New(pool), complete: complete}
}

type Info struct {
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
	Profile     *Profile   `json:"profile"`
	Agents      int        `json:"agents"`
	Uses        int        `json:"uses"`
}

func (s *Service) List(ctx context.Context) ([]Info, error) {
	rows, err := s.q.Skills(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Info, len(rows))
	for i, r := range rows {
		out[i] = infoOf(r)
	}
	agents, _ := s.q.ComputerAgents(ctx)
	for i := range out {
		for _, a := range agents {
			if mayUse(a.Skills, out[i].Name) {
				out[i].Agents++
			}
		}
	}
	return out, nil
}

func infoOf(r query.SkillsRow) Info {
	t := r.UpdatedAt
	sk := Info{
		ID: r.ID, Name: r.Name, Description: r.Description, License: r.License, Source: r.Source,
		SourceURL: r.SourceUrl, Path: r.Path, Ref: r.Ref, Size: int(r.Size), Files: int(r.Files), Enabled: r.Enabled,
		UpdatedAt: &t,
	}
	if len(r.Profile) > 0 {
		var p Profile
		if json.Unmarshal(r.Profile, &p) == nil {
			sk.Profile = &p
		}
	}
	return sk
}

func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool) error {
	n, err := s.q.SetSkillEnabled(ctx, query.SetSkillEnabledParams{ID: id, Enabled: enabled})
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

func (s *Service) Delete(ctx context.Context, id string) error {
	n, err := s.q.DeleteSkill(ctx, id)
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

type Found struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	License     string `json:"license"`
	Path        string `json:"path"`
	Files       int    `json:"files"`
	Size        int    `json:"size"`
	Installed   bool   `json:"installed"`

	archive []byte
}

func (s *Service) Preview(ctx context.Context, source string) ([]Found, error) {
	src, err := ParseSource(source)
	if err != nil {
		return nil, err
	}
	found, _, err := fetch(ctx, src)
	if err != nil {
		return nil, err
	}
	return s.mark(ctx, found)
}

func (s *Service) mark(ctx context.Context, found []Found) ([]Found, error) {
	rows, err := s.q.Skills(ctx)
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

func (s *Service) Install(ctx context.Context, userID, source string, names []string) ([]Found, error) {
	src, err := ParseSource(source)
	if err != nil {
		return nil, err
	}
	found, ref, err := fetch(ctx, src)
	if err != nil {
		return nil, err
	}
	return s.save(ctx, userID, "github", src.Display, ref, pick(found, names))
}

func (s *Service) InstallZip(ctx context.Context, userID, filename string, data []byte) ([]Found, error) {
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
	return s.save(ctx, userID, "upload", filename, "", found)
}

func (s *Service) Update(ctx context.Context, userID, id string) ([]Found, error) {
	row, err := s.q.SkillSource(ctx, id)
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
	found, ref, err := fetch(ctx, src)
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
	return s.save(ctx, userID, "github", src.Display, ref, hit[:1])
}

func pick(found []Found, names []string) []Found {
	if len(names) == 0 {
		return found
	}
	var out []Found
	for _, f := range found {
		if slices.Contains(names, f.Name) {
			out = append(out, f)
		}
	}
	return out
}

func (s *Service) save(ctx context.Context, userID, source, sourceURL, ref string, found []Found) ([]Found, error) {
	if len(found) == 0 {
		return nil, apperr.Invalidf("没有找到要安装的技能")
	}
	// 技能数据与生成 profile 的后台任务在同一事务内提交，避免出现技能已入库但缺失 profile 任务的情况。
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		names := make([]string, len(found))
		for i, f := range found {
			if _, err := q.UpsertSkill(ctx, query.UpsertSkillParams{
				Name: f.Name, Description: f.Description,
				License: f.License, Source: source, SourceUrl: sourceURL, Path: f.Path, Ref: ref, Archive: f.archive,
				Size: int32(f.Size), Files: int32(f.Files), CreatedBy: db.NilIfEmpty(userID),
			}); err != nil {
				return err
			}
			names[i] = f.Name
		}
		return s.queueProfiles(ctx, tx, names)
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// Usable 是智能体能用的一个技能。
type Usable struct {
	Name, Description string
	archive           []byte
}

// ForAgent 返回智能体能用的技能：已启用，并且 agents.skills（allowed）允许。
func (s *Service) ForAgent(ctx context.Context, allowed json.RawMessage) ([]Usable, error) {
	rows, err := s.q.EnabledSkillArchives(ctx)
	if err != nil {
		return nil, err
	}
	var out []Usable
	for _, r := range rows {
		if mayUse(allowed, r.Name) {
			out = append(out, Usable{Name: r.Name, Description: r.Description, archive: r.Archive})
		}
	}
	return out, nil
}

// allowList 解析 agents.skills。all 为 true 表示没有限制（字段为 null），可以用全部已启用的技能。
func allowList(raw json.RawMessage) (names []string, all bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}
	_ = json.Unmarshal(raw, &names)
	return names, false
}

func mayUse(raw json.RawMessage, name string) bool {
	names, all := allowList(raw)
	return all || slices.Contains(names, name)
}
