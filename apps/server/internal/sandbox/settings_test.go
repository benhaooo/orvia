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
)

var deploymentSandbox = config.Sandbox{
	APIURL: "https://cube.example.com/", APIKey: "deploy-key", ProxyURL: "https://proxy.example.com",
	Domain: "sbx.example.com", Template: "tpl-default",
}

// formOf 模拟管理后台：把读到的配置原样回填表单，API Key 留空。
func formOf(st Settings) Input {
	return Input{
		Enabled: st.Enabled, APIURL: st.APIURL, ProxyURL: st.ProxyURL, Domain: st.Domain, Network: st.Network,
		AllowDomains: st.AllowDomains, MaxRunning: st.MaxRunning, IdleMinutes: st.IdleMinutes, KeepDays: st.KeepDays,
		MaxPaused: st.MaxPaused, FileDays: st.FileDays,
	}
}

func TestFirstSaveKeepsDeploymentDefaults(t *testing.T) {
	ctx := context.Background()
	s := New(dbtest.Pool(t), crypto.New("test"), deploymentSandbox)

	before, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	in := formOf(before)
	in.MaxRunning = 5
	after, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if after.apiKey != "deploy-key" || after.Template != "tpl-default" || !after.Ready() || after.MaxRunning != 5 {
		t.Fatalf("after first save = %+v key=%q, want deployment key and template kept", after, after.apiKey)
	}

	// 再存一次（此时已有配置行）结果不变。
	again, err := s.Save(ctx, formOf(after))
	if err != nil {
		t.Fatal(err)
	}
	if again.apiKey != "deploy-key" || again.Template != "tpl-default" {
		t.Fatalf("second save lost defaults: %+v", again)
	}

	// 改用自己的服务地址时不能带走部署的密钥。
	in = formOf(again)
	in.APIURL = "https://other.example.com"
	own, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if own.apiKey != "" || own.HasKey {
		t.Fatal("deployment key went to a custom sandbox address")
	}
}

// fillRoom 把并发上限设为 1 并占满。
func fillRoom(t *testing.T, s *Service) {
	t.Helper()
	ctx := context.Background()
	st, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	in := formOf(st)
	in.MaxRunning = 1
	if _, err := s.Save(ctx, in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.q.ClaimEphemeral(ctx, 600); err != nil {
		t.Fatal(err)
	}
}

func TestConvertDoesNotWaitForRoom(t *testing.T) {
	s := New(dbtest.Pool(t), crypto.New("test"), deploymentSandbox)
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
	pool := dbtest.Pool(t)
	s := New(pool, crypto.New("test"), deploymentSandbox)
	fillRoom(t, s)
	roomPoll = 50 * time.Millisecond
	t.Cleanup(func() { roomPoll = 5 * time.Second })

	done := make(chan error, 1)
	go func() {
		_, err := s.withRoom(ctx, &seat{ephemeral: time.Minute}, 10*time.Second, func() (*Sandbox, error) { return &Sandbox{}, nil })
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if _, err := pool.Exec(ctx, `update sandbox_settings set max_running = 2`); err != nil {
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
