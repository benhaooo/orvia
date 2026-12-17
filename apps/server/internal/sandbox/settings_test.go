package sandbox

import (
	"context"
	"errors"
	"testing"
	"time"

	"orvia/internal/files"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

var deploymentSandbox = config.Sandbox{
	APIURL: "https://cube.example.com/", APIKey: "deploy-key", ProxyURL: "https://proxy.example.com",
	Domain: "sbx.example.com", Template: "tpl-default",
}

// newService 返回一个已按 env 完成首次启动导入的沙箱服务。
func newService(t *testing.T, env config.Sandbox) *Service {
	t.Helper()
	pool := dbtest.Pool(t)
	box := crypto.New("test")
	if err := ImportEnv(context.Background(), query.New(pool), box, env); err != nil {
		t.Fatal(err)
	}
	return New(pool, box)
}

// formOf 模拟管理后台：把读到的配置原样回填表单，API Key 留空。
func formOf(st Settings) Input {
	return Input{
		Enabled: st.Enabled, APIURL: st.APIURL, ProxyURL: st.ProxyURL, Domain: st.Domain, Network: st.Network,
		AllowDomains: st.AllowDomains, MaxRunning: st.MaxRunning, IdleMinutes: st.IdleMinutes, KeepDays: st.KeepDays,
		MaxPaused: st.MaxPaused, FileDays: st.FileDays,
	}
}

func TestEnvImportedOnceThenSavedAsIs(t *testing.T) {
	ctx := context.Background()
	s := newService(t, deploymentSandbox)

	st, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.APIURL != "https://cube.example.com" || st.apiKey != "deploy-key" || st.Template != "tpl-default" || !st.Ready() {
		t.Fatalf("imported = %+v key=%q", st, st.apiKey)
	}

	in := formOf(st)
	in.MaxRunning = 5
	saved, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if saved.apiKey != "deploy-key" || saved.Template != "tpl-default" || saved.MaxRunning != 5 {
		t.Fatalf("saving the form as shown lost settings: %+v key=%q", saved, saved.apiKey)
	}

	// 再次启动（环境变量变了）不覆盖后台改过的配置。
	if err := ImportEnv(ctx, s.q, s.box, config.Sandbox{APIURL: "https://changed.example.com", APIKey: "other"}); err != nil {
		t.Fatal(err)
	}
	again, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again.APIURL != "https://cube.example.com" || again.apiKey != "deploy-key" || again.MaxRunning != 5 {
		t.Fatalf("restart overwrote settings: %+v key=%q", again, again.apiKey)
	}

	// 改了服务地址又没填新密钥时，不把旧密钥发给新地址。
	in = formOf(again)
	in.APIURL = "https://other.example.com"
	moved, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if moved.HasKey {
		t.Fatal("the stored key went to a different sandbox address")
	}
}

func TestNoSandboxEnvImportsDisabledRow(t *testing.T) {
	st, err := newService(t, config.Sandbox{}).Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Enabled || st.Ready() || st.MaxRunning != 2 {
		t.Fatalf("settings without SANDBOX_* = %+v, want a disabled row with defaults", st)
	}
}

// fillRoom 把并发上限设为 1 并占满。
func fillRoom(t *testing.T, s *Service) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `update sandbox_settings set max_running = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.q.ClaimEphemeral(ctx, 600); err != nil {
		t.Fatal(err)
	}
}

func TestConvertDoesNotWaitForRoom(t *testing.T) {
	s := newService(t, deploymentSandbox)
	fillRoom(t, s)

	start := time.Now()
	_, err := s.ConvertToPDF(context.Background(), "a.docx", []byte("doc"))
	if !errors.Is(err, files.ErrBusy) {
		t.Fatalf("err = %v, want files.ErrBusy so the preview job snoozes", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("waited %v for a place", d)
	}
}

func TestWaitingSeesRaisedLimit(t *testing.T) {
	ctx := context.Background()
	s := newService(t, deploymentSandbox)
	fillRoom(t, s)
	roomPoll = 50 * time.Millisecond
	t.Cleanup(func() { roomPoll = 5 * time.Second })

	done := make(chan error, 1)
	go func() {
		_, err := s.withRoom(ctx, &seat{ephemeral: time.Minute}, 10*time.Second, func() (*Sandbox, error) { return &Sandbox{}, nil })
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if _, err := s.pool.Exec(ctx, `update sandbox_settings set max_running = 2`); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a waiting claim did not see the raised limit")
	}
}
