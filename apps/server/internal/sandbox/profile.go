package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// Profile is how a skill is shown to admins and employees: a Chinese name, what it does, its group and icon, and
// things employees might ask an agent for. Skills come with only an English name and a description written for the
// model; the model writes the profile from SKILL.md after the skill is installed, and admins can edit it.
type Profile struct {
	Title    string   `json:"title"`
	Summary  string   `json:"summary"`
	Details  string   `json:"details"`
	Category string   `json:"category"`
	Icon     string   `json:"icon"`
	Examples []string `json:"examples"`
}

// Categories group skills on the admin page, in this order.
var Categories = []string{"docs", "data", "design", "writing", "research", "dev", "other"}

var categoryNames = "docs 办公文档（Word、PPT、Excel、PDF 等文件）；data 数据分析；design 设计（海报、配图、配色）；" +
	"writing 写作（润色、翻译、文案）；research 调研（搜索、整理资料）；dev 开发（代码、网页、接口）；other 其他"

// Icons are the pictures the admin console draws for skills.
var Icons = []string{"doc", "slides", "sheet", "pdf", "chart", "image", "palette", "pen", "search", "code", "mail", "calendar", "translate", "sparkles"}

var categoryIcon = map[string]string{"docs": "doc", "data": "chart", "design": "palette", "writing": "pen", "research": "search", "dev": "code", "other": "sparkles"}

// Clean trims a profile to what the console shows; Title is required.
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

// SetProfile saves a profile an admin edited.
func (s *Service) SetProfile(ctx context.Context, tenantID, name string, p Profile) (Profile, error) {
	p, err := p.Clean()
	if err != nil {
		return p, err
	}
	return p, s.saveProfile(ctx, tenantID, name, p)
}

func (s *Service) saveProfile(ctx context.Context, tenantID, name string, p Profile) error {
	raw, _ := json.Marshal(p)
	n, err := s.q.SetSkillProfile(ctx, query.SetSkillProfileParams{TenantID: tenantID, Name: name, Profile: raw})
	if err == nil && n == 0 {
		return apperr.ErrNotFound
	}
	return err
}

// RewriteProfile writes a skill's profile again: the recommended one when there is one, else by the model.
func (s *Service) RewriteProfile(ctx context.Context, tenantID, name string) (Profile, error) {
	sk, _, err := s.skillInfo(ctx, tenantID, name)
	if err != nil {
		return Profile{}, err
	}
	p, err := s.writeProfile(ctx, tenantID, sk.Name, sk.SourceURL)
	if err != nil {
		return p, err
	}
	return p, s.saveProfile(ctx, tenantID, name, p)
}

// writeProfile gives a skill's recommended profile, or asks the model for one.
func (s *Service) writeProfile(ctx context.Context, tenantID, name, sourceURL string) (Profile, error) {
	for _, r := range recommended {
		if r.Name == name && r.Source == sourceURL {
			return r.Profile, nil
		}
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
	out, err := s.Describe(ctx, profileSystem, fmt.Sprintf(profilePrompt, name, md))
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

// profileWork writes missing profiles in the background, one skill at a time. Kick wakes it after an install.
type profileWork struct {
	once   sync.Once
	kick   chan struct{}
	failed map[string]time.Time
}

// KickProfiles asks the background writer to look for skills without a profile.
func (s *Service) KickProfiles() {
	if s.profiles.kick == nil {
		return
	}
	select {
	case s.profiles.kick <- struct{}{}:
	default:
	}
}

// StartProfiles starts the background writer; it first catches up on skills installed while it was not running.
func (s *Service) StartProfiles(ctx context.Context) {
	s.profiles.once.Do(func() {
		s.profiles.kick = make(chan struct{}, 1)
		s.profiles.failed = map[string]time.Time{}
		go func() {
			// Also every hour, for skills the model could not describe before.
			retry := time.NewTicker(time.Hour)
			defer retry.Stop()
			for {
				s.fillProfiles(ctx)
				select {
				case <-ctx.Done():
					return
				case <-s.profiles.kick:
				case <-retry.C:
				}
			}
		}()
	})
}

func (s *Service) fillProfiles(ctx context.Context) {
	rows, err := s.q.SkillsWithoutProfile(ctx)
	if err != nil {
		if ctx.Err() == nil && !db.NoRows(err) {
			slog.Warn("skill profiles: list", "err", err)
		}
		return
	}
	for _, r := range rows {
		key := r.TenantID + "/" + r.Name
		// A skill the model could not describe is tried again an hour later, or when an admin asks.
		if t, ok := s.profiles.failed[key]; ok && time.Since(t) < time.Hour {
			continue
		}
		p, err := s.writeProfile(ctx, r.TenantID, r.Name, r.SourceUrl)
		if err == nil {
			err = s.saveProfile(ctx, r.TenantID, r.Name, p)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.profiles.failed[key] = time.Now()
			slog.Warn("skill profiles: write", "skill", r.Name, "err", err)
			continue
		}
		delete(s.profiles.failed, key)
	}
}
