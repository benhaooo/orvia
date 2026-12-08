package tooldesc

import (
	"reflect"
	"testing"
)

func TestFromMeta(t *testing.T) {
	d := FromMeta(map[string]any{"orvia": map[string]any{"kind": "search", "summary": "q", "confirm": []any{map[string]any{"label": "发给", "arg": "to"}}}})
	if d.Kind != KindSearch || d.Summary != "q" || len(d.Confirm) != 1 || d.Confirm[0].Label != "发给" {
		t.Fatalf("%+v", d)
	}
	if got := FromMeta(map[string]any{"orvia": "nonsense"}); !reflect.DeepEqual(got, Desc{}) {
		t.Fatalf("malformed meta should be empty: %+v", got)
	}
	if got := FromMeta(nil); !reflect.DeepEqual(got, Desc{}) {
		t.Fatal("no meta")
	}
}

func TestSummaryAndConfirm(t *testing.T) {
	d := Desc{Summary: "paths", Confirm: []Field{{"发给", "to"}, {"内容", "text"}, {"附件", "missing"}}}
	args := map[string]any{"paths": []any{"a.pptx", "b.docx"}, "to": "张三", "text": "下午开会"}
	if got := d.SummaryOf(args); got != "a.pptx、b.docx" {
		t.Errorf("summary %q", got)
	}
	if got := d.ConfirmLines(args); !reflect.DeepEqual(got, []string{"**发给**：张三", "**内容**：下午开会"}) {
		t.Errorf("confirm %q", got)
	}
	if (Desc{}).ConfirmLines(args) != nil {
		t.Error("no fields listed means the caller's fallback")
	}
}

func TestSourcesFromMeta(t *testing.T) {
	got := SourcesFromMeta(map[string]any{"orvia": map[string]any{"sources": []any{
		map[string]any{"title": "制度手册", "url": "https://kms.example/1", "snippet": "第三章"},
		map[string]any{"title": "  ", "url": "https://kms.example/2"},
	}}})
	if len(got) != 1 || got[0].Title != "制度手册" || got[0].URL != "https://kms.example/1" {
		t.Fatalf("%+v", got)
	}
}
