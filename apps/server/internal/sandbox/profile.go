package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"orvia/internal/models"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db/query"
)

type Profile struct {
	Title    string   `json:"title"`
	Summary  string   `json:"summary"`
	Details  string   `json:"details"`
	Category string   `json:"category"`
	Icon     string   `json:"icon"`
	Examples []string `json:"examples"`
}

var Categories = []string{"docs", "data", "design", "writing", "research", "dev", "other"}

var categoryNames = "docs 办公文档（Word、PPT、Excel、PDF 等文件）；data 数据分析；design 设计（海报、配图、配色）；" +
	"writing 写作（润色、翻译、文案）；research 调研（搜索、整理资料）；dev 开发（代码、网页、接口）；other 其他"

var Icons = []string{"doc", "slides", "sheet", "pdf", "chart", "image", "palette", "pen", "search", "code", "mail", "calendar", "translate", "sparkles"}

var categoryIcon = map[string]string{"docs": "doc", "data": "chart", "design": "palette", "writing": "pen", "research": "search", "dev": "code", "other": "sparkles"}

func (p Profile) Clean() (Profile, error) {
	p.Title = clipText(p.Title, 20)
	p.Summary = clipText(p.Summary, 60)
	p.Details = clipText(p.Details, 400)
	if p.Title == "" {
		return p, apperr.Invalidf("名称不能为空")
	}
	if !contains(Categories, p.Category) {
		p.Category = "other"
	}
	if !contains(Icons, p.Icon) {
		p.Icon = categoryIcon[p.Category]
	}
	ex := []string{}
	for _, e := range p.Examples {
		if e = clipText(e, 40); e != "" && len(ex) < 5 {
			ex = append(ex, e)
		}
	}
	p.Examples = ex
	return p, nil
}

func clipText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n])
	}
	return s
}

func (s *Service) SetProfile(ctx context.Context, tenantID, name string, p Profile) (Profile, error) {
	p, err := p.Clean()
	if err != nil {
		return p, err
	}
	return p, s.saveProfile(ctx, tenantID, name, p)
}

func profileJSON(p Profile) ([]byte, error) { return json.Marshal(p) }

func (s *Service) saveProfile(ctx context.Context, tenantID, name string, p Profile) error {
	raw, _ := profileJSON(p)
	n, err := s.q.SetSkillProfile(ctx, query.SetSkillProfileParams{TenantID: tenantID, Name: name, Profile: raw})
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

func (s *Service) RewriteProfile(ctx context.Context, tenantID, name string) (Profile, error) {
	sk, err := s.skillInfo(ctx, tenantID, name)
	if err != nil {
		return Profile{}, err
	}
	p, err := s.writeProfile(ctx, tenantID, sk.Name, sk.SourceURL)
	if err != nil {
		return p, err
	}
	return p, s.saveProfile(ctx, tenantID, name, p)
}

func recommendedProfile(name, sourceURL string) *Profile {
	for _, r := range recommended {
		if r.Name == name && r.Source == sourceURL {
			return &r.Profile
		}
	}
	return nil
}

func (s *Service) writeProfile(ctx context.Context, tenantID, name, sourceURL string) (Profile, error) {
	if p := recommendedProfile(name, sourceURL); p != nil {
		return *p, nil
	}
	if s.Describe == nil {
		return Profile{}, apperr.Invalidf("没有配置模型，不能自动生成，请手动填写")
	}
	files, err := s.skillFiles(ctx, tenantID, SkillInfo{Name: name})
	if err != nil {
		return Profile{}, err
	}
	md := string(files["SKILL.md"])
	if utf8.RuneCountInString(md) > 6000 {
		md = string([]rune(md)[:6000])
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := s.Describe(ctx, tenantID, profileSystem, fmt.Sprintf(profilePrompt, name, md))
	if u, ok := models.IsUnavailable(err); ok {
		return Profile{}, u
	}
	if err != nil {
		return Profile{}, apperr.Invalidf("生成失败：%v", err)
	}
	var p Profile
	if i, j := strings.Index(out, "{"), strings.LastIndex(out, "}"); i < 0 || j < i || json.Unmarshal([]byte(out[i:j+1]), &p) != nil {
		return Profile{}, apperr.Invalidf("生成失败：模型没有按格式回答")
	}
	return p.Clean()
}

const profileSystem = "你给企业内部 AI 智能体用的技能写中文名片，给管理员和员工看。员工不懂技术，名片要让他们一眼看懂这个技能能帮自己办成什么事。只输出一个 JSON 对象。"

var profilePrompt = `技能的文件夹名：%s

它的 SKILL.md（可能截断）：
<skill>
%s
</skill>

按下面的格式输出 JSON：
{
  "title": "中文名，2 到 8 个字，说清是做什么的，比如「Word 文档」「海报设计」「文字润色」",
  "summary": "一句话用途，15 到 30 个字，写员工能拿它做出什么，不提实现技术和英文术语",
  "details": "两三句话：能做哪些事、适合什么场景、有什么限制，60 到 150 个字，不提实现技术",
  "category": "下面之一：` + categoryNames + `",
  "icon": "下面之一：doc 文档、slides 演示、sheet 表格、pdf、chart 图表、image 图片、palette 配色、pen 写作、search 搜索、code 代码、mail 邮件、calendar 日程、translate 翻译、sparkles 其他",
  "examples": ["员工会对智能体说的话，2 到 3 句，每句不超过 20 个字"]
}`
