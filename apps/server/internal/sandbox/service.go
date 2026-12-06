package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// Network policies for sandboxes' own outbound traffic.
const (
	NetworkOpen      = "open"
	NetworkAllowlist = "allowlist"
	NetworkClosed    = "closed"
)

// Service manages sandboxes, their settings and the file library.
type Service struct {
	pool *db.Pool
	q    *query.Queries
	box  *crypto.Box
	def  config.Sandbox

	// Describe asks the deployment's model for a short answer; it writes skill profiles. Nil when no model is set.
	Describe func(ctx context.Context, system, prompt string) (string, error)
	// Jobs queues background work (skill profiles); nil in tools that run without the queue.
	Jobs Jobs
}

func New(pool *db.Pool, box *crypto.Box, def config.Sandbox) *Service {
	return &Service{pool: pool, q: query.New(pool), box: box, def: def}
}

// Settings are a tenant's sandbox service and rules.
type Settings struct {
	Enabled      bool     `json:"enabled"`
	APIURL       string   `json:"apiUrl"`
	HasKey       bool     `json:"hasKey"`
	ProxyURL     string   `json:"proxyUrl"`
	Domain       string   `json:"domain"`
	Template     string   `json:"template"`
	Network      string   `json:"network"`
	AllowDomains []string `json:"allowDomains"`
	MaxRunning   int      `json:"maxRunning"`
	IdleMinutes  int      `json:"idleMinutes"`
	KeepDays     int      `json:"keepDays"`
	MaxPaused    int      `json:"maxPaused"`
	FileDays     int      `json:"fileDays"`
	// Specs are the templates agents may pick; Template is the default.
	Specs []Spec `json:"specs"`

	apiKey string
}

// Settings reads a tenant's settings; the deployment's defaults fill what was never set.
func (s *Service) Settings(ctx context.Context, tenantID string) (Settings, error) {
	row, err := s.q.SandboxSettings(ctx, tenantID)
	if db.NoRows(err) {
		// Never saved: on when the deployment names a sandbox service.
		row = query.SandboxSetting{Enabled: s.def.APIURL != "", Network: NetworkOpen, AllowDomains: []string{}, MaxRunning: 2, IdleMinutes: 10, KeepDays: 7,
			MaxPaused: 20, FileDays: 90}
	} else if err != nil {
		return Settings{}, err
	}
	st := Settings{Enabled: row.Enabled, APIURL: row.ApiUrl, ProxyURL: row.ProxyUrl, Domain: row.Domain, Template: row.Template,
		Network: row.Network, AllowDomains: row.AllowDomains, MaxRunning: int(row.MaxRunning), IdleMinutes: int(row.IdleMinutes),
		KeepDays: int(row.KeepDays), MaxPaused: int(row.MaxPaused), FileDays: int(row.FileDays)}
	st.Specs = []Spec{}
	if len(row.Specs) > 0 {
		_ = json.Unmarshal(row.Specs, &st.Specs)
	}
	if row.ApiKey != nil {
		if k, err := s.box.Decrypt(*row.ApiKey); err == nil {
			st.apiKey = k
		} else {
			slog.Warn("sandbox api key cannot be decrypted (SECRET_KEY changed?)", "tenant", tenantID)
		}
	}
	// The deployment's service is used whole or not at all: its proxy, domain or template with another service's
	// address (or its key sent there) would not work, or would leak.
	if st.APIURL == "" {
		st.APIURL, st.apiKey, st.ProxyURL, st.Domain = s.def.APIURL, s.def.APIKey, s.def.ProxyURL, s.def.Domain
		if st.Template == "" {
			st.Template = s.def.Template
		}
	}
	st.HasKey = st.apiKey != ""
	return st, nil
}

// Ready: sandboxes are switched on and the service is configured.
func (st Settings) Ready() bool {
	return st.Enabled && st.APIURL != "" && st.ProxyURL != "" && st.Domain != ""
}

func (st Settings) client() *Client {
	return NewClient(Endpoint{APIURL: st.APIURL, APIKey: st.apiKey, ProxyURL: st.ProxyURL, Domain: st.Domain})
}

func (st Settings) idle() time.Duration { return time.Duration(max(st.IdleMinutes, 1)) * time.Minute }

// Input is a change to the settings from the admin console. An empty APIKey keeps the stored one.
type Input struct {
	Enabled  bool   `json:"enabled"`
	APIURL   string `json:"apiUrl"`
	APIKey   string `json:"apiKey"`
	ProxyURL string `json:"proxyUrl"`
	Domain   string `json:"domain"`
	// Template is used only when the settings are first saved; the specs change it afterwards.
	Template     string   `json:"template"`
	Network      string   `json:"network"`
	AllowDomains []string `json:"allowDomains"`
	MaxRunning   int      `json:"maxRunning"`
	IdleMinutes  int      `json:"idleMinutes"`
	KeepDays     int      `json:"keepDays"`
	MaxPaused    int      `json:"maxPaused"`
	FileDays     int      `json:"fileDays"`
}

var domainRe = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

func (in *Input) clean() error {
	for _, u := range []*string{&in.APIURL, &in.ProxyURL} {
		*u = strings.TrimRight(strings.TrimSpace(*u), "/")
		if *u == "" {
			continue
		}
		p, err := url.Parse(*u)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
			return apperr.Invalidf("地址格式不对：%s", *u)
		}
	}
	in.Domain = strings.TrimSpace(in.Domain)
	in.Template = strings.TrimSpace(in.Template)
	switch in.Network {
	case NetworkOpen, NetworkAllowlist, NetworkClosed:
	default:
		return apperr.Invalidf("网络策略不对")
	}
	domains, err := cleanDomains(in.AllowDomains)
	if err != nil {
		return err
	}
	in.AllowDomains = domains
	if in.Network == NetworkAllowlist && len(domains) == 0 {
		return apperr.Invalidf("白名单模式至少要填一个域名")
	}
	bounds := []struct {
		v        *int
		lo, hi   int
		name     string
		fallback int
	}{
		{&in.MaxRunning, 1, 200, "同时运行上限", 2}, {&in.IdleMinutes, 1, 120, "空闲暂停时间", 10},
		{&in.KeepDays, 1, 90, "销毁时间", 7}, {&in.MaxPaused, 0, 10000, "暂停保留数量", 20}, {&in.FileDays, 1, 3650, "文件保留天数", 90},
	}
	for _, b := range bounds {
		if *b.v < b.lo || *b.v > b.hi {
			return apperr.Invalidf("%s要在 %d 到 %d 之间", b.name, b.lo, b.hi)
		}
	}
	return nil
}

// Save stores the settings.
func (s *Service) Save(ctx context.Context, tenantID string, in Input) (Settings, error) {
	if err := in.clean(); err != nil {
		return Settings{}, err
	}
	var key *string
	if k := strings.TrimSpace(in.APIKey); k != "" {
		sealed := s.box.Encrypt(k)
		key = &sealed
	} else if row, err := s.q.SandboxSettings(ctx, tenantID); err == nil {
		// The stored key only ever goes to the address it was given for: a new address without a key has none.
		if row.ApiUrl == in.APIURL {
			key = row.ApiKey
		}
	} else if !db.NoRows(err) {
		// Saving now would drop the stored key.
		return Settings{}, err
	}
	_, err := s.q.UpsertSandboxSettings(ctx, query.UpsertSandboxSettingsParams{TenantID: tenantID, Enabled: in.Enabled, ApiUrl: in.APIURL,
		ApiKey: key, ProxyUrl: in.ProxyURL, Domain: in.Domain, Template: in.Template, Network: in.Network, AllowDomains: in.AllowDomains,
		MaxRunning: int32(in.MaxRunning), IdleMinutes: int32(in.IdleMinutes), KeepDays: int32(in.KeepDays), MaxPaused: int32(in.MaxPaused),
		FileDays: int32(in.FileDays)})
	if err != nil {
		return Settings{}, err
	}
	return s.Settings(ctx, tenantID)
}

// Test checks the service answers with the given settings (an empty key means the stored one).
func (s *Service) Test(ctx context.Context, tenantID string, in Input) error {
	cur, err := s.Settings(ctx, tenantID)
	if err != nil {
		return err
	}
	// Only the connection is tested: limits being typed do not stop it.
	in.Network = NetworkOpen
	in.MaxRunning, in.IdleMinutes, in.KeepDays, in.MaxPaused, in.FileDays = cur.MaxRunning, cur.IdleMinutes, cur.KeepDays, cur.MaxPaused, cur.FileDays
	if err := in.clean(); err != nil {
		return err
	}
	key := strings.TrimSpace(in.APIKey)
	// The stored key only ever goes to the address it was stored for.
	if key == "" && strings.TrimRight(in.APIURL, "/") == strings.TrimRight(cur.APIURL, "/") {
		key = cur.apiKey
	}
	if in.APIURL == "" {
		return apperr.Invalidf("请填写沙箱服务地址")
	}
	c := NewClient(Endpoint{APIURL: in.APIURL, APIKey: key})
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.Ping(tctx); err != nil {
		// The status only: what an arbitrary address answered is not shown back.
		var ae *apiError
		if errors.As(err, &ae) {
			if ae.status == http.StatusUnauthorized || ae.status == http.StatusForbidden {
				return apperr.Invalidf("沙箱服务拒绝了这个 API Key（%d）", ae.status)
			}
			return apperr.Invalidf("沙箱服务返回了错误（%d）", ae.status)
		}
		if errors.Is(err, ErrGone) {
			return apperr.Invalidf("这个地址不是沙箱服务的控制接口（404）")
		}
		return apperr.Invalidf("连不上沙箱服务：%s", err.Error())
	}
	return nil
}

// Upload keeps a file an employee attached on the web, until a message sends it to the agent.
func (s *Service) Upload(ctx context.Context, tenantID, conversationID, userID, name string, data []byte) (File, error) {
	if len(data) == 0 {
		return File{}, apperr.Invalidf("文件是空的")
	}
	if len(data) > maxFile {
		return File{}, apperr.Invalidf("文件不能超过 %d MB", maxFile>>20)
	}
	name = safeName(name)
	sum := sha256.Sum256(data)
	row, err := s.insertFile(ctx, query.InsertFileParams{TenantID: tenantID, ConversationID: conversationID, UserID: nilIfEmpty(userID),
		Source: "input", Path: "inputs/" + name, Name: name, MimeType: mimeOf(name), Size: int64(len(data)),
		Sha256: hex.EncodeToString(sum[:]), Content: data})
	if err != nil {
		return File{}, err
	}
	return File{ID: row.ID, Name: name, MimeType: mimeOf(name), Size: int64(len(data)), Version: int(row.Version)}, nil
}

// Live is a sandbox for the admin console.
type Live struct {
	ConversationID string    `json:"conversationId"`
	SandboxID      string    `json:"sandboxId"`
	Kind           string    `json:"kind"`
	Title          *string   `json:"title"`
	User           string    `json:"user"`
	State          string    `json:"state"`
	CreatedAt      time.Time `json:"createdAt"`
	LastUsedAt     time.Time `json:"lastUsedAt"`
	MemoryMB       int       `json:"memoryMB"`
	Deleted        bool      `json:"deleted"`
	Template       string    `json:"template"`
	Network        string    `json:"network"`
}

// Overview is the admin console's sandbox page.
type Overview struct {
	Settings  Settings `json:"settings"`
	Sandboxes []Live   `json:"sandboxes"`
	Files     int      `json:"files"`
	FileBytes int64    `json:"fileBytes"`
	// Error: the service could not be reached for the live states.
	Error string `json:"error,omitempty"`
}

func (s *Service) Overview(ctx context.Context, tenantID string) (*Overview, error) {
	st, err := s.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.LiveSandboxes(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := &Overview{Settings: st, Sandboxes: []Live{}}
	states := map[string]Info{}
	if st.APIURL != "" {
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		infos, err := st.client().List(lctx)
		cancel()
		if err != nil {
			out.Error = err.Error()
		}
		for _, i := range infos {
			states[i.ID] = i
		}
	}
	for _, r := range rows {
		l := Live{ConversationID: r.ConversationID, SandboxID: r.SandboxID, Kind: r.Kind, Title: r.Title, User: r.LastUser,
			CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, Deleted: r.ConversationDeletedAt != nil, State: "unknown",
			Template: r.Template, Network: r.Network}
		if i, ok := states[r.SandboxID]; ok {
			l.State, l.MemoryMB = i.State, i.MemoryMB
		} else if out.Error == "" {
			l.State = "gone"
		}
		out.Sandboxes = append(out.Sandboxes, l)
	}
	if fs, err := s.q.TenantFileStats(ctx, tenantID); err == nil {
		out.Files, out.FileBytes = int(fs.Files), fs.Bytes
	}
	return out, nil
}

// Destroy kills a conversation's sandbox now. Its delivered files and attachments stay in the library.
func (s *Service) Destroy(ctx context.Context, tenantID, conversationID string) error {
	row, err := s.q.ConversationSandbox(ctx, conversationID)
	if db.NoRows(err) || (err == nil && row.TenantID != tenantID) {
		return apperr.ErrNotFound
	}
	if err != nil {
		return err
	}
	st, err := s.Settings(ctx, tenantID)
	if err != nil {
		return err
	}
	if st.APIURL != "" {
		if err := st.client().Kill(ctx, row.SandboxID); err != nil {
			return err
		}
	}
	return s.q.KillSandboxRow(ctx, conversationID)
}

// Cleanup destroys sandboxes past their time (and those of deleted conversations) and deletes expired files.
func (s *Service) Cleanup(ctx context.Context) error {
	tenants, err := s.q.SandboxTenants(ctx)
	if err != nil {
		return err
	}
	if err := s.q.DeleteExpiredEphemeral(ctx); err != nil {
		slog.Warn("sandbox cleanup: previews", "err", err)
	}
	for _, tenantID := range tenants {
		st, err := s.Settings(ctx, tenantID)
		if err != nil {
			slog.Warn("sandbox cleanup: settings", "tenant", tenantID, "err", err)
			continue
		}
		doomed, err := s.q.SandboxesToKill(ctx, query.SandboxesToKillParams{TenantID: tenantID, KeepDays: int32(st.KeepDays),
			MaxPaused: int32(st.MaxPaused), IdleMinutes: int32(st.IdleMinutes)})
		if err != nil {
			slog.Warn("sandbox cleanup", "err", err)
			continue
		}
		c := st.client()
		for _, d := range doomed {
			// A place claimed for a sandbox that never got its id has nothing on the service to destroy.
			if st.APIURL != "" && d.SandboxID != "" {
				kctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				err := c.Kill(kctx, d.SandboxID)
				cancel()
				if err != nil && !errors.Is(err, ErrGone) {
					slog.Warn("kill sandbox", "sandbox", d.SandboxID, "err", err)
					continue
				}
			}
			_ = s.q.KillSandboxRow(ctx, d.ConversationID)
		}
		if n, err := s.q.DeleteExpiredFiles(ctx, query.DeleteExpiredFilesParams{TenantID: tenantID, Days: int32(st.FileDays)}); err != nil {
			slog.Warn("delete expired files", "err", err)
		} else if n > 0 || len(doomed) > 0 {
			slog.Info("sandbox cleanup", "tenant", tenantID, "sandboxes", len(doomed), "files", n)
		}
	}
	return nil
}

// insertFile adds a version of a file and queues its preview. The version is the latest plus one; when two writes
// of the same path meet, the later one tries again with the next number.
func (s *Service) insertFile(ctx context.Context, p query.InsertFileParams) (query.InsertFileRow, error) {
	for try := 0; ; try++ {
		row, err := s.q.InsertFile(ctx, p)
		if err == nil {
			s.queuePreview(ctx, p.TenantID, row.ID, p.Name, p.Source)
		}
		if !db.UniqueViolation(err) || try == 4 {
			return row, err
		}
	}
}

// friendly turns service errors into words for the model and the employee.
func friendly(err error) error {
	switch {
	case errors.Is(err, ErrNoCapacity):
		return errors.New("沙箱暂时都在使用中，请稍后再试")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("沙箱没有及时响应")
	}
	return fmt.Errorf("沙箱出错：%v", err)
}
