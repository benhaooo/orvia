package sandbox

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLive runs against a real sandbox service; it is skipped unless SANDBOX_LIVE_API is set, e.g.
//
//	SANDBOX_LIVE_API=http://127.0.0.1:3000 SANDBOX_LIVE_KEY=... SANDBOX_LIVE_PROXY=http://127.0.0.1:80 \
//	SANDBOX_LIVE_DOMAIN=cube.app SANDBOX_LIVE_TEMPLATE=orvia-sandbox go test -run TestLive ./internal/sandbox
func TestLive(t *testing.T) {
	api := os.Getenv("SANDBOX_LIVE_API")
	if api == "" {
		t.Skip("SANDBOX_LIVE_API not set")
	}
	c := NewClient(Endpoint{APIURL: api, APIKey: os.Getenv("SANDBOX_LIVE_KEY"), ProxyURL: os.Getenv("SANDBOX_LIVE_PROXY"),
		Domain: os.Getenv("SANDBOX_LIVE_DOMAIN")})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	start := time.Now()
	sbx, err := c.Create(ctx, CreateOptions{Template: os.Getenv("SANDBOX_LIVE_TEMPLATE"), Idle: 3 * time.Minute,
		Network: os.Getenv("SANDBOX_LIVE_NETWORK"), Metadata: map[string]string{"app": "orvia", "purpose": "live-test"}})
	if err != nil {
		t.Fatal("create:", err)
	}
	t.Logf("created %s in %s", sbx.ID, time.Since(start))
	defer func() {
		if err := c.Kill(context.Background(), sbx.ID); err != nil {
			t.Error("kill:", err)
		}
	}()

	out, err := sbx.Run(ctx, "whoami; pwd; python3 -c 'import pptx, docx, openpyxl, matplotlib; print(\"libs ok\")'; soffice --version | head -1; fc-list :lang=zh | head -1; echo err >&2; exit 3",
		"/workspace", time.Minute, nil)
	if err != nil {
		t.Fatal("run:", err)
	}
	t.Logf("exit=%d\nstdout:\n%s\nstderr:\n%s", out.ExitCode, out.Stdout, out.Stderr)
	if out.ExitCode != 3 || !strings.Contains(out.Stdout, "libs ok") || !strings.Contains(out.Stderr, "err") {
		t.Errorf("unexpected run result: %+v", out)
	}

	out, err = sbx.Run(ctx, "sleep 30", "/workspace", 2*time.Second, nil)
	if err != nil || !out.TimedOut {
		t.Errorf("timeout: %+v %v", out, err)
	}

	if err := sbx.MakeDir(ctx, outputsDir); err != nil {
		t.Fatal("mkdir:", err)
	}
	if err := sbx.WriteFile(ctx, outputsDir+"/中文 名字.txt", []byte("你好\n")); err != nil {
		t.Fatal("write:", err)
	}
	data, err := sbx.ReadFile(ctx, outputsDir+"/中文 名字.txt", 1<<20)
	if err != nil || string(data) != "你好\n" {
		t.Fatalf("read: %q %v", data, err)
	}
	if _, err := sbx.ReadFile(ctx, "/nope", 1<<20); !NotFound(err) {
		t.Errorf("missing file: %v", err)
	}
	entries, err := sbx.List(ctx, outputsDir, 3)
	if err != nil || len(entries) != 1 || entries[0].Size != int64(len("你好\n")) || entries[0].Modified.IsZero() {
		t.Errorf("list: %+v %v", entries, err)
	}

	if err := writeSkills(ctx, sbx, nil); err != nil {
		t.Fatal("skills:", err)
	}
	// A Chinese deck with pptxgenjs (what PPT skills use), rendered to page images.
	script := `const P = require("pptxgenjs"); const p = new P(); p.layout = "LAYOUT_16x9";
let s = p.addSlide(); s.addText("测试汇报", {x: 0.5, y: 2, w: 9, h: 1, fontSize: 40, bold: true, fontFace: "Microsoft YaHei", isTextBox: true});
s = p.addSlide(); s.addChart(p.charts.BAR, [{name: "活跃", labels: ["7月", "8月", "9月"], values: [820, 1010, 1280]}], {x: 0.5, y: 0.5, w: 9, h: 4.5});
p.writeFile({fileName: "/workspace/outputs/测试.pptx"}).then(() => console.log("written"));`
	if err := sbx.WriteFile(ctx, "/workspace/make.js", []byte(script)); err != nil {
		t.Fatal(err)
	}
	out, err = sbx.Run(ctx, "node make.js && cd /workspace"+
		" && soffice --headless --convert-to pdf --outdir /workspace/render outputs/测试.pptx >/dev/null && pdftoppm -png -r 60 render/测试.pdf render/page && ls render",
		"/workspace", 3*time.Minute, nil)
	if err != nil {
		t.Fatal("deck:", err)
	}
	t.Logf("deck exit=%d\n%s\n%s", out.ExitCode, out.Stdout, out.Stderr)
	if out.ExitCode != 0 || !strings.Contains(out.Stdout, "page-1.png") {
		t.Errorf("deck failed")
	}
	if dir := os.Getenv("SANDBOX_LIVE_KEEP_PNG"); dir != "" {
		for _, name := range []string{"render/page-1.png", "render/page-2.png"} {
			if png, err := sbx.ReadFile(ctx, workspace+"/"+name, 5<<20); err == nil {
				_ = os.WriteFile(dir+"/"+strings.TrimPrefix(name, "render/"), png, 0o644)
			}
		}
	}

	again, err := c.Connect(ctx, sbx.ID, 3*time.Minute)
	if err != nil {
		t.Fatal("connect:", err)
	}
	if _, err := again.ReadFile(ctx, outputsDir+"/测试.pptx", maxFile); err != nil {
		t.Error("read after connect:", err)
	}
}
