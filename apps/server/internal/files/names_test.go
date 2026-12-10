package files

import "testing"

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"../../etc/passwd": "passwd", "a:b?.txt": "a_b_.txt", "": "file", "季度 汇报.pptx": "季度 汇报.pptx"} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q", in, got)
		}
	}
	if mimeOf("A.PPTX") != mimeTypes[".pptx"] || mimeOf("x.unknownext") != "application/octet-stream" {
		t.Error("mimeOf")
	}
}
