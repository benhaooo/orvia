package sandbox

import (
	"context"
	"errors"
	"testing"
	"time"

	"orvia/internal/files"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
)

// newService 返回一个已填好沙箱服务地址和密钥的沙箱服务。
func newService(t *testing.T) *Service {
	t.Helper()
	s := New(dbtest.Pool(t), crypto.New("test"))
	st, err := s.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	in := formOf(st)
	in.Enabled, in.APIURL, in.APIKey = true, "https://cube.example.com/", "first-key"
	in.ProxyURL, in.Domain = "https://proxy.example.com", "sbx.example.com"
	if _, err := s.Save(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	return s
}

// formOf 模拟管理后台：把读到的配置原样回填表单，API Key 留空。
func formOf(st Settings) Input {
	return Input{
		Enabled: st.Enabled, APIURL: st.APIURL, ProxyURL: st.ProxyURL, Domain: st.Domain, Network: st.Network,
		AllowDomains: st.AllowDomains, MaxRunning: st.MaxRunning, IdleMinutes: st.IdleMinutes, KeepDays: st.KeepDays,
		MaxPaused: st.MaxPaused, FileDays: st.FileDays,
	}
}

func TestFreshInstallHasDisabledSettings(t *testing.T) {
	st, err := New(dbtest.Pool(t), crypto.New("test")).Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Enabled || st.Ready() || st.HasKey || st.Template != "orvia-sandbox" || st.MaxRunning != 2 {
		t.Fatalf("settings of a fresh install = %+v", st)
	}
}

func TestSavingTheFormKeepsTheKey(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	st, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.APIURL != "https://cube.example.com" || st.apiKey != "first-key" || !st.Ready() {
		t.Fatalf("settings = %+v key=%q", st, st.apiKey)
	}

	in := formOf(st)
	in.MaxRunning = 5
	saved, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if saved.apiKey != "first-key" || saved.Template != "orvia-sandbox" || saved.MaxRunning != 5 {
		t.Fatalf("saving the form as shown lost settings: %+v key=%q", saved, saved.apiKey)
	}

	// 改了服务地址又没填新密钥时，不把旧密钥发给新地址。
	in.APIURL = "https://other.example.com"
	moved, err := s.Save(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if moved.HasKey {
		t.Fatal("the stored key went to a different sandbox address")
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
	s := newService(t)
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
	s := newService(t)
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
