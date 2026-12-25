package skills

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"orvia/internal/platform/apperr"
)

// Source 是 GitHub 上的一个技能来源：仓库，可选的分支或标签、子目录、技能名。
type Source struct {
	Owner, Repo, Ref string
	Path, Skill      string
	Display          string
}

var (
	ghOwner = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	ghPart  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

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

func fetch(ctx context.Context, src Source) ([]Found, string, error) {
	// codeload 返回与 GitHub API tarball 接口相同的压缩包，且不受未认证 API 每小时 60 次/IP 的速率限制。
	ref := "HEAD"
	if src.Ref != "" {
		parts := strings.Split(src.Ref, "/")
		for i, p := range parts {
			parts[i] = url.PathEscape(p)
		}
		ref = strings.Join(parts, "/")
	}
	u := fmt.Sprintf("https://codeload.github.com/%s/%s/tar.gz/%s", url.PathEscape(src.Owner), url.PathEscape(src.Repo), ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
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
	// 解压后的总流大小同样需要设限：下面即便跳过文件也会先解压流数据，压缩炸弹可能用很小的压缩包撑出极大体积。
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
		// GitHub tarball 会在全局 PAX header 中记录 commit，随后各文件条目以 <repo>-<ref>/… 开头。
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
		// 若指定了子路径，除该目录外仅额外保留仓库根目录的 license 文件（供未自带协议文件的技能兜底识别）。
		if !ok || (src.Path != "" && name != src.Path && !strings.HasPrefix(name, src.Path+"/") && !slices.Contains(licenseFiles, name)) {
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
