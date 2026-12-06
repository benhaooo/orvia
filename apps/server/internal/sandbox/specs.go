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

// Spec is a sandbox template the admin lets agents use, under a name employees and admins understand
// (标准、大内存 …). The template's own size (CPU, memory, disk) is fixed when it is built on the sandbox service.
type Spec struct {
	Template    string `json:"template"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Computer is an agent's own sandbox setup; empty fields follow the tenant's defaults.
type Computer struct {
	// Spec is the template of one of the tenant's specs.
	Spec string `json:"spec,omitempty"`
	// Network is open, allowlist or closed.
	Network      string   `json:"network,omitempty"`
	AllowDomains []string `json:"allowDomains,omitempty"`
}

// ParseComputer reads agents.computer (null = defaults).
func ParseComputer(raw json.RawMessage) Computer {
	var c Computer
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &c)
	}
	return c
}

// Clean checks an agent's computer setup from the admin console.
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
	// Sorted and without repeats: the list is part of a sandbox's network key, and the same domains typed in
	// another order must not replace every sandbox.
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > 200 {
		return nil, apperr.Invalidf("域名最多 200 个")
	}
	return out, nil
}

// machine is what a run's sandbox is created with.
type machine struct {
	Template     string
	Network      string
	AllowDomains []string
}

// key identifies the setup; a sandbox made with another one is replaced.
func (m machine) key() string {
	if m.Network == NetworkAllowlist {
		return m.Network + ":" + strings.Join(m.AllowDomains, ",")
	}
	return m.Network
}

// machine resolves an agent's computer against the tenant's settings. A spec that was removed falls back to the
// default.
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

// Templates lists the templates on the sandbox service, for picking specs.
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

// SpecsInput replaces the specs and picks the default one (a template among them).
type SpecsInput struct {
	Specs   []Spec `json:"specs"`
	Default string `json:"default"`
}

// SaveSpecs stores the specs agents may pick from.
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
		// Without specs the default template stays what it is; it is not set from here.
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

// ensureRow writes the settings in effect now (the deployment's defaults) when the tenant never saved any, so that
// changing one part does not reset the rest.
func (s *Service) ensureRow(ctx context.Context, tenantID string) error {
	if _, err := s.q.SandboxSettings(ctx, tenantID); !db.NoRows(err) {
		return err
	}
	st, err := s.Settings(ctx, tenantID)
	if err != nil {
		return err
	}
	_, err = s.Save(ctx, tenantID, Input{Enabled: st.Enabled, Network: st.Network, AllowDomains: st.AllowDomains,
		MaxRunning: st.MaxRunning, IdleMinutes: st.IdleMinutes, KeepDays: st.KeepDays, MaxPaused: st.MaxPaused, FileDays: st.FileDays})
	return err
}
