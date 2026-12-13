package sandbox

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

type Spec struct {
	Template    string `json:"template"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Computer 是单个智能体的沙箱覆盖配置；留空的字段沿用租户默认设置。
type Computer struct {
	Spec string `json:"spec,omitempty"`
	// Network 取值为 open、allowlist 或 closed。
	Network      string   `json:"network,omitempty"`
	AllowDomains []string `json:"allowDomains,omitempty"`
}

func ParseComputer(raw json.RawMessage) Computer {
	var c Computer
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &c)
	}
	return c
}

func (c *Computer) Clean() error {
	c.Spec = strings.TrimSpace(c.Spec)
	if len(c.Spec) > 200 {
		return apperr.Invalidf("规格不对")
	}
	switch c.Network {
	case "":
		c.AllowDomains = nil
		return nil
	case NetworkOpen, NetworkClosed:
		c.AllowDomains = nil
		return nil
	case NetworkAllowlist:
	default:
		return apperr.Invalidf("网络策略不对")
	}
	domains, err := cleanDomains(c.AllowDomains)
	if err != nil {
		return err
	}
	if len(domains) == 0 {
		return apperr.Invalidf("白名单模式至少要填一个域名")
	}
	c.AllowDomains = domains
	return nil
}

func cleanDomains(list []string) ([]string, error) {
	out := []string{}
	for _, d := range list {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if !domainRe.MatchString(d) {
			return nil, apperr.Invalidf("域名格式不对：%s", d)
		}
		out = append(out, d)
	}
	// 排序并去重：域名列表会参与计算沙箱的 network key，不能因为输入顺序不同就误判配置变化而重建所有沙箱。
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > 200 {
		return nil, apperr.Invalidf("域名最多 200 个")
	}
	return out, nil
}

type machine struct {
	Template     string
	Network      string
	AllowDomains []string
}

func (m machine) key() string {
	if m.Network == NetworkAllowlist {
		return m.Network + ":" + strings.Join(m.AllowDomains, ",")
	}
	return m.Network
}

// machine 结合租户默认设置解析智能体最终使用的沙箱配置；若智能体绑定的规格已被删除，则回退到租户默认模板。
func (st Settings) machine(c Computer) machine {
	m := machine{Template: st.Template, Network: st.Network, AllowDomains: st.AllowDomains}
	for _, sp := range st.Specs {
		if c.Spec != "" && sp.Template == c.Spec {
			m.Template = sp.Template
		}
	}
	if c.Network != "" {
		m.Network, m.AllowDomains = c.Network, c.AllowDomains
	}
	return m
}

func (s *Service) Templates(ctx context.Context, tenantID string) ([]Template, error) {
	st, err := s.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if st.APIURL == "" {
		return []Template{}, nil
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := st.client().Templates(tctx)
	if err != nil {
		return nil, apperr.Invalidf("读取模板失败：%s", err.Error())
	}
	if list == nil {
		list = []Template{}
	}
	return list, nil
}

type SpecsInput struct {
	Specs   []Spec `json:"specs"`
	Default string `json:"default"`
}

func (s *Service) SaveSpecs(ctx context.Context, tenantID string, in SpecsInput) (Settings, error) {
	seen := map[string]bool{}
	specs := []Spec{}
	for _, sp := range in.Specs {
		sp.Template, sp.Name, sp.Description = strings.TrimSpace(sp.Template), strings.TrimSpace(sp.Name), strings.TrimSpace(sp.Description)
		if sp.Template == "" || len(sp.Template) > 200 {
			return Settings{}, apperr.Invalidf("请选择模板")
		}
		if sp.Name == "" || utf8.RuneCountInString(sp.Name) > 20 {
			return Settings{}, apperr.Invalidf("规格名称必填，最多 20 个字")
		}
		if utf8.RuneCountInString(sp.Description) > 200 {
			return Settings{}, apperr.Invalidf("说明最多 200 个字")
		}
		if seen[sp.Template] {
			return Settings{}, apperr.Invalidf("模板 %s 重复了", sp.Template)
		}
		seen[sp.Template] = true
		specs = append(specs, sp)
	}
	if len(specs) > 20 {
		return Settings{}, apperr.Invalidf("最多 20 个规格")
	}
	def := strings.TrimSpace(in.Default)
	if len(specs) > 0 && !seen[def] {
		def = specs[0].Template
	}
	if len(specs) == 0 {
		// 清空规格列表时保留当前默认模板不变，不在此处覆盖。
		cur, err := s.Settings(ctx, tenantID)
		if err != nil {
			return Settings{}, err
		}
		def = cur.Template
	}
	if err := s.ensureRow(ctx, tenantID); err != nil {
		return Settings{}, err
	}
	raw, _ := json.Marshal(specs)
	if _, err := s.q.SetSandboxSpecs(ctx, query.SetSandboxSpecsParams{TenantID: tenantID, Specs: raw, Template: def}); err != nil {
		return Settings{}, err
	}
	return s.Settings(ctx, tenantID)
}

// ensureRow 在租户尚未保存过沙箱配置时，先把当前生效的默认配置落库，避免单独修改某一项时把其余默认值重置。
func (s *Service) ensureRow(ctx context.Context, tenantID string) error {
	if _, err := s.q.SandboxSettings(ctx, tenantID); !db.NoRows(err) {
		return err
	}
	st, err := s.Settings(ctx, tenantID)
	if err != nil {
		return err
	}
	_, err = s.Save(ctx, tenantID, Input{
		Enabled: st.Enabled, Network: st.Network, AllowDomains: st.AllowDomains,
		MaxRunning: st.MaxRunning, IdleMinutes: st.IdleMinutes, KeepDays: st.KeepDays, MaxPaused: st.MaxPaused, FileDays: st.FileDays,
	})
	return err
}
