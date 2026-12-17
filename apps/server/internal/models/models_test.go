package models

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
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
		{"", "deepseek"}:       ProtocolAnthropic,
		{"openai", "deepseek"}: ProtocolOpenAI,
		{"", "qwen"}:           ProtocolOpenAI,
		{"", "anthropic"}:      ProtocolAnthropic,
		{"", "gemini"}:         ProtocolGoogle,
		{"gemini", ""}:         ProtocolGoogle,
		{"openai", "x"}:        ProtocolOpenAI,
	}
	for in, want := range cases {
		if got := envProtocol(in[0], in[1]); got != want {
			t.Errorf("%v: %s, want %s", in, got, want)
		}
	}
}

func testService(t *testing.T) (*Service, *db.Pool) {
	t.Helper()
	pool := dbtest.Pool(t)
	return New(pool, crypto.New("test")), pool
}

func newAgent(t *testing.T, pool *db.Pool, modelID *string) string {
	t.Helper()
	var id string
	err := pool.QueryRow(context.Background(), `insert into agents (name, system_prompt, model_id, persona) values ('a', 'p', $1, '{}') returning id`,
		modelID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustService(t *testing.T, s *Service, name, base, key string) string {
	t.Helper()
	id, err := s.CreateService(context.Background(), ServiceInput{Name: name, Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: base, APIKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustModel(t *testing.T, s *Service, serviceID, model string) string {
	t.Helper()
	id, err := s.CreateModel(context.Background(), serviceID, ModelInput{Model: model})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestKeyStaysWithItsService(t *testing.T) {
	s, _ := testService(t)
	ctx := context.Background()

	a := mustService(t, s, "A", "https://a.example.com/v1", "key-a")
	b := mustService(t, s, "B", "https://b.example.com/v1", "key-b")
	ma := mustModel(t, s, a, "model-a")
	mb := mustModel(t, s, b, "model-b")

	cfg, err := s.Resolve(ctx, &mb)
	if err != nil || cfg.APIKey != "key-b" || cfg.BaseURL != "https://b.example.com/v1" {
		t.Fatalf("model of B: %+v %v", cfg, err)
	}
	cfg, err = s.Resolve(ctx, nil)
	if err != nil || cfg.Model != "model-a" || cfg.APIKey != "key-a" {
		t.Fatalf("the first model becomes the default: %+v %v", cfg, err)
	}

	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "key-a") || strings.Contains(string(raw), "key-b") {
		t.Fatal("the list exposes a key")
	}

	in := ServiceInput{Name: "A", Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: "https://evil.example.com/v1"}
	if err := s.UpdateService(ctx, a, in); err == nil {
		t.Fatal("base URL changed without a new key")
	}
	if _, err := s.Test(ctx, TestInput{ServiceID: a, Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: in.BaseURL, Model: "model-a"}); err == nil {
		t.Fatal("test sent the stored key to a new base URL")
	}
	in.APIKey = "key-new"
	if err := s.UpdateService(ctx, a, in); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := s.Resolve(ctx, &ma); cfg.APIKey != "key-new" || cfg.BaseURL != in.BaseURL {
		t.Fatalf("after the change: %+v", cfg)
	}
}

func TestInUseCannotBeDisabledOrDeleted(t *testing.T) {
	s, pool := testService(t)
	ctx := context.Background()

	svc := mustService(t, s, "S", "https://s.example.com", "k")
	def := mustModel(t, s, svc, "default")
	used := mustModel(t, s, svc, "used")
	free := mustModel(t, s, svc, "free")
	newAgent(t, pool, &used)

	off := false
	for _, id := range []string{def, used} {
		if err := s.UpdateModel(ctx, id, ModelInput{Model: "x-" + id, Enabled: &off}); err == nil {
			t.Errorf("model %s in use was disabled", id)
		}
		if err := s.DeleteModel(ctx, id); err == nil {
			t.Errorf("model %s in use was deleted", id)
		}
	}
	in := ServiceInput{Name: "S", Provider: ProviderCustom, API: ProtocolOpenAI, BaseURL: "https://s.example.com", Enabled: &off}
	if err := s.UpdateService(ctx, svc, in); err == nil {
		t.Error("service in use was disabled")
	}
	if err := s.DeleteService(ctx, svc); err == nil {
		t.Error("service in use was deleted")
	}

	if err := s.UpdateModel(ctx, free, ModelInput{Model: "free", Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if err := s.Usable(ctx, free); err == nil {
		t.Error("a disabled model is usable")
	}
	if err := s.SetDefault(ctx, free); err == nil {
		t.Error("a disabled model became the default")
	}
	if _, err := s.Resolve(ctx, &free); err == nil {
		t.Error("a disabled model resolved")
	} else if _, ok := IsUnavailable(err); !ok {
		t.Errorf("want Unavailable, got %v", err)
	}
	if err := s.DeleteModel(ctx, free); err != nil {
		t.Fatal(err)
	}
}

func TestNoModelsNoDefault(t *testing.T) {
	s, _ := testService(t)
	if _, err := s.Resolve(context.Background(), nil); err == nil {
		t.Fatal("a deployment without models has a default")
	} else if _, ok := IsUnavailable(err); !ok {
		t.Errorf("want Unavailable, got %v", err)
	}
}

func TestImportEnvOnce(t *testing.T) {
	s, pool := testService(t)
	ctx := context.Background()
	q := query.New(pool)
	llm := config.LLM{Provider: "deepseek", Model: "deepseek-v4-pro", APIKey: "env-key"}

	if err := ImportEnv(ctx, q, s.box, llm); err != nil {
		t.Fatal(err)
	}
	cfg, err := s.Resolve(ctx, nil)
	if err != nil || cfg.APIKey != "env-key" || cfg.BaseURL != "https://api.deepseek.com/anthropic" || cfg.API != "anthropic" || cfg.ContextWindow != 1_048_576 || cfg.Price.Output == 0 {
		t.Fatalf("imported: %+v %v", cfg, err)
	}
	llm.APIKey = "changed"
	if err := ImportEnv(ctx, q, s.box, llm); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := s.Resolve(ctx, nil); cfg.APIKey != "env-key" {
		t.Fatal("env imported twice")
	}
}
