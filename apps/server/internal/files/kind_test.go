package files

import "testing"

func TestPreviewOf(t *testing.T) {
	cases := []struct {
		name string
		size int64
		want PreviewKind
	}{
		{"报告.PDF", 1, PreviewPDF},
		{"周报.pptx", 1, PreviewOffice},
		{"老表.xls", 1, PreviewOffice},
		{"销售.xlsx", 1 << 20, PreviewSheet},
		{"大表.xlsx", maxSheetFile + 1, PreviewOffice},
		{"图.JPG", 1, PreviewImage},
		{"说明.md", 1, PreviewMarkdown},
		{"页面.html", 1, PreviewText},
		{"矢量.svg", 1, PreviewNone},
		{"压缩包.zip", 1, PreviewNone},
		{"没有扩展名", 1, PreviewNone},
	}
	for _, c := range cases {
		if got := PreviewOf(c.name, c.size); got != c.want {
			t.Errorf("PreviewOf(%q, %d) = %q, want %q", c.name, c.size, got, c.want)
		}
	}
}
