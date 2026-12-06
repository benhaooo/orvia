package sandbox

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestEnvelopes(t *testing.T) {
	var b bytes.Buffer
	writeEnvelope(&b, 0, []byte(`{"event":{"data":{"stdout":"aGk="}}}`))
	writeEnvelope(&b, 0, []byte(`{"event":{"end":{"exitCode":2,"status":"exit status 2"}}}`))
	writeEnvelope(&b, 2, []byte(`{}`))
	var got []string
	err := readEnvelopes(&b, func(flags byte, data []byte) error {
		if flags&2 != 0 {
			return io.EOF
		}
		got = append(got, string(data))
		return nil
	})
	if err != io.EOF || len(got) != 2 {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestPathsAndNames(t *testing.T) {
	cases := map[string]string{"outputs/a.pptx": "/workspace/outputs/a.pptx", "/workspace/outputs/../x": "/workspace/x", " /tmp/a ": "/tmp/a"}
	for in, want := range cases {
		if got := resolve(in); got != want {
			t.Errorf("resolve(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]string{"../../etc/passwd": "passwd", "a:b?.txt": "a_b_.txt", "": "file", "季度 汇报.pptx": "季度 汇报.pptx"} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q", in, got)
		}
	}
	if mimeOf("A.PPTX") != mimeTypes[".pptx"] || mimeOf("x.unknownext") != "application/octet-stream" {
		t.Error("mimeOf")
	}
}

func TestClipKeepsBothEnds(t *testing.T) {
	s := strings.Repeat("a", 100) + strings.Repeat("b", 100)
	c := clip(s, 50)
	if !strings.HasPrefix(c, "aaaa") || !strings.HasSuffix(c, "bbbb") || !strings.Contains(c, "省略") {
		t.Errorf("clip: %q", c)
	}
}

func TestSettingsInput(t *testing.T) {
	in := Input{Network: NetworkAllowlist, AllowDomains: []string{" PyPI.org ", "*.example.com", "pypi.org"}, MaxRunning: 2, IdleMinutes: 10, KeepDays: 7, FileDays: 90}
	if err := in.clean(); err != nil || strings.Join(in.AllowDomains, ",") != "*.example.com,pypi.org" {
		t.Errorf("clean (sorted, no repeats): %v %v", err, in.AllowDomains)
	}
	bad := Input{Network: NetworkAllowlist, MaxRunning: 2, IdleMinutes: 10, KeepDays: 7, FileDays: 90}
	if bad.clean() == nil {
		t.Error("allowlist without domains accepted")
	}
	bad = Input{Network: NetworkOpen, MaxRunning: 0, IdleMinutes: 10, KeepDays: 7, FileDays: 90}
	if bad.clean() == nil {
		t.Error("zero running limit accepted")
	}
}

func TestParseSpec(t *testing.T) {
	for in, want := range map[string][2]int{"cpu=1000m,mem=512Mi": {1000, 512}, "cpu=2,mem=2Gi": {2000, 2048}, "": {0, 0}} {
		if c, m := parseSpec(in); c != want[0] || m != want[1] {
			t.Errorf("parseSpec(%q) = %d, %d; want %v", in, c, m, want)
		}
	}
}

func TestMachine(t *testing.T) {
	st := Settings{Template: "std", Network: NetworkOpen, Specs: []Spec{{Template: "std"}, {Template: "big"}}}
	if m := st.machine(Computer{}); m.Template != "std" || m.key() != "open" {
		t.Errorf("defaults: %+v", m)
	}
	m := st.machine(Computer{Spec: "big", Network: NetworkAllowlist, AllowDomains: []string{"pypi.org"}})
	if m.Template != "big" || m.key() != "allowlist:pypi.org" {
		t.Errorf("own setup: %+v %s", m, m.key())
	}
	if m := st.machine(Computer{Spec: "removed"}); m.Template != "std" {
		t.Errorf("removed spec should fall back: %+v", m)
	}
}

func TestParseAliases(t *testing.T) {
	type edit struct {
		Path   string  `json:"path"`
		OldStr string  `json:"old_str"`
		Text   *string `json:"file_text"`
	}
	v, err := parse[edit](json.RawMessage(`{"file_path":"/a","old_string":"x","content":"hi"}`))
	if err != nil || v.Path != "/a" || v.OldStr != "x" || v.Text == nil || *v.Text != "hi" {
		t.Fatalf("aliases not applied: %+v %v", v, err)
	}
	v, _ = parse[edit](json.RawMessage(`{"path":"/b","file_path":"/a"}`))
	if v.Path != "/b" {
		t.Fatalf("the real name wins: %+v", v)
	}
}

func TestCappedOutput(t *testing.T) {
	var c capped
	c.Write([]byte("start "))
	for range 3000 {
		c.Write(bytes.Repeat([]byte("x"), 1000))
	}
	c.Write([]byte(" end"))
	out := c.String()
	if len(out) > maxKept+200 || !strings.HasPrefix(out, "start ") || !strings.HasSuffix(out, " end") || !strings.Contains(out, "中间省略了") {
		t.Errorf("capped output: %d bytes, head %q, tail %q", len(out), out[:10], out[len(out)-10:])
	}
	var small capped
	small.Write([]byte("hello"))
	if small.String() != "hello" {
		t.Errorf("small output changed: %q", small.String())
	}
}
