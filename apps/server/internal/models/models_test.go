package models

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

func TestCleanURL(t *testing.T) {
	for _, bad := range []string{"", "ftp://x.com", "api.deepseek.com", "https://user:pass@x.com", "file:///etc/passwd"} {
		if _, err := cleanURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if got, err := cleanURL(" https://api.deepseek.com/ "); err != nil || got != "https://api.deepseek.com" {
		t.Errorf("got %q %v", got, err)
	}
}

func TestModelInputLimits(t *testing.T) {
	big, small := int32(20_000_000), int32(100)
	for _, in := range []ModelInput{
		{},
		{Model: "m", ContextWindow: &big},
		{Model: "m", CompactLimit: &small},
		{Model: "m", MaxOutput: &small},
	} {
		if _, err := in.clean(); err == nil {
			t.Errorf("%+v accepted", in)
		}
	}
	in := ModelInput{Model: " deepseek-v4-pro "}
	if _, err := in.clean(); err != nil || in.Name != "deepseek-v4-pro" {
		t.Errorf("name defaults to the model: %+v %v", in, err)
	}
}

func TestEnvProtocol(t *testing.T) {
	cases := map[[2]string]Protocol{
		{"", "deepseek"}:  ProtocolOpenAI,
		{"", "anthropic"}: ProtocolAnthropic,
		{"", "gemini"}:    ProtocolGoogle,
		{"gemini", ""}:    ProtocolGoogle,
		{"openai", "x"}:   ProtocolOpenAI,
	}
	for in, want := range cases {
		if got := envProtocol(in[0], in[1]); got != want {
			t.Errorf("%v: %s, want %s", in, got, want)
		}
	}
}

// 以下测试需要一个空库：设置 ORVIA_TEST_DATABASE_URL。
func testService(t *testing.T) (*Service, *db.Pool) {
	t.Helper()
	url := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to an empty database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return New(pool, crypto.New("test")), pool
}

// newTenant 建一个排在最后的租户，不影响其他包按「第一个租户」取数据的测试。
func newTenant(t *testing.T, pool *db.Pool) string {
	t.Helper()
	var id string
	err := pool.QueryRow(context.Background(), `insert into tenants (slug, name, created_at)
		values ('models-' || gen_random_uuid(), '模型测试', now() + interval '100 years') returning id`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newAgent(t *testing.T, pool *db.Pool, tenantID string, modelID *string) string {
	t.Helper()
	var id string
	err := pool.QueryRow(context.Background(), `insert into agents (tenant_id, name, system_prompt, model_id, persona) values ($1, 'a', 'p', $2, '{}') returning id`,
		tenantID, modelID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustService(t *testing.T, s *Service, tenantID, name, base, key string) string {
	t.Helper()
	id, err := s.CreateService(context.Background(), tenantID, ServiceInput{Name: name, Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: base, APIKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustModel(t *testing.T, s *Service, tenantID, serviceID, model string) string {
	t.Helper()
	id, err := s.CreateModel(context.Background(), tenantID, serviceID, ModelInput{Model: model})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestKeyStaysWithItsService(t *testing.T) {
	s, pool := testService(t)
	ctx := context.Background()
	tenant := newTenant(t, pool)

	a := mustService(t, s, tenant, "A", "https://a.example.com/v1", "key-a")
	b := mustService(t, s, tenant, "B", "https://b.example.com/v1", "key-b")
	ma := mustModel(t, s, tenant, a, "model-a")
	mb := mustModel(t, s, tenant, b, "model-b")

	cfg, err := s.Resolve(ctx, tenant, &mb)
	if err != nil || cfg.APIKey != "key-b" || cfg.BaseURL != "https://b.example.com/v1" {
		t.Fatalf("model of B: %+v %v", cfg, err)
	}
	cfg, err = s.Resolve(ctx, tenant, nil)
	if err != nil || cfg.Model != "model-a" || cfg.APIKey != "key-a" {
		t.Fatalf("the first model becomes the default: %+v %v", cfg, err)
	}

	list, err := s.List(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "key-a") || strings.Contains(string(raw), "key-b") {
		t.Fatal("the list exposes a key")
	}

	in := ServiceInput{Name: "A", Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: "https://evil.example.com/v1"}
	if err := s.UpdateService(ctx, tenant, a, in); err == nil {
		t.Fatal("base URL changed without a new key")
	}
	if _, err := s.Test(ctx, tenant, TestInput{ServiceID: a, Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: in.BaseURL, Model: "model-a"}); err == nil {
		t.Fatal("test sent the stored key to a new base URL")
	}
	in.APIKey = "key-new"
	if err := s.UpdateService(ctx, tenant, a, in); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := s.Resolve(ctx, tenant, &ma); cfg.APIKey != "key-new" || cfg.BaseURL != in.BaseURL {
		t.Fatalf("after the change: %+v", cfg)
	}
}

func TestInUseCannotBeDisabledOrDeleted(t *testing.T) {
	s, pool := testService(t)
	ctx := context.Background()
	tenant := newTenant(t, pool)

	svc := mustService(t, s, tenant, "S", "https://s.example.com", "k")
	def := mustModel(t, s, tenant, svc, "default")
	used := mustModel(t, s, tenant, svc, "used")
	free := mustModel(t, s, tenant, svc, "free")
	newAgent(t, pool, tenant, &used)

	off := false
	for _, id := range []string{def, used} {
		if err := s.UpdateModel(ctx, tenant, id, ModelInput{Model: "x-" + id, Enabled: &off}); err == nil {
			t.Errorf("model %s in use was disabled", id)
		}
		if err := s.DeleteModel(ctx, tenant, id); err == nil {
			t.Errorf("model %s in use was deleted", id)
		}
	}
	in := ServiceInput{Name: "S", Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: "https://s.example.com", Enabled: &off}
	if err := s.UpdateService(ctx, tenant, svc, in); err == nil {
		t.Error("service in use was disabled")
	}
	if err := s.DeleteService(ctx, tenant, svc); err == nil {
		t.Error("service in use was deleted")
	}

	if err := s.UpdateModel(ctx, tenant, free, ModelInput{Model: "free", Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if err := s.Usable(ctx, tenant, free); err == nil {
		t.Error("a disabled model is usable")
	}
	if err := s.SetDefault(ctx, tenant, free); err == nil {
		t.Error("a disabled model became the default")
	}
	if _, err := s.Resolve(ctx, tenant, &free); err == nil {
		t.Error("a disabled model resolved")
	} else if _, ok := IsUnavailable(err); !ok {
		t.Errorf("want Unavailable, got %v", err)
	}
	if err := s.DeleteModel(ctx, tenant, free); err != nil {
		t.Fatal(err)
	}
}

func TestOtherTenantsModelIsNotUsable(t *testing.T) {
	s, pool := testService(t)
	ctx := context.Background()
	mine, theirs := newTenant(t, pool), newTenant(t, pool)
	svc := mustService(t, s, theirs, "T", "https://t.example.com", "their-key")
	id := mustModel(t, s, theirs, svc, "theirs")

	if err := s.Usable(ctx, mine, id); err == nil {
		t.Fatal("another tenant's model is usable")
	}
	if _, err := s.Resolve(ctx, mine, &id); err == nil {
		t.Fatal("another tenant's model resolved")
	}
	if _, err := s.Resolve(ctx, mine, nil); err == nil {
		t.Fatal("a tenant without models has a default")
	} else if _, ok := IsUnavailable(err); !ok {
		t.Errorf("want Unavailable, got %v", err)
	}
	if err := s.UpdateService(ctx, mine, svc, ServiceInput{Name: "T", Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: "https://t.example.com"}); err == nil {
		t.Fatal("updated another tenant's service")
	}
}

func TestImportEnvOnce(t *testing.T) {
	s, pool := testService(t)
	ctx := context.Background()
	tenant := newTenant(t, pool)
	q := query.New(pool)
	llm := config.LLM{Provider: "deepseek", Model: "deepseek-v4-pro", APIKey: "env-key"}

	if err := ImportEnv(ctx, q, s.box, llm, tenant); err != nil {
		t.Fatal(err)
	}
	cfg, err := s.Resolve(ctx, tenant, nil)
	if err != nil || cfg.APIKey != "env-key" || cfg.BaseURL != "https://api.deepseek.com" || cfg.ContextWindow != 1_048_576 || cfg.Price.Output == 0 {
		t.Fatalf("imported: %+v %v", cfg, err)
	}
	llm.APIKey = "changed"
	if err := ImportEnv(ctx, q, s.box, llm, tenant); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := s.Resolve(ctx, tenant, nil); cfg.APIKey != "env-key" {
		t.Fatal("env imported twice")
	}
}
