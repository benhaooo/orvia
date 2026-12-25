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
	d := Desc{Confirm: []Field{{"发给", "to"}, {"内容", "text"}, {"附件", "missing"}}}
	args := map[string]any{"paths": []any{"a.pptx", "b.docx"}, "to": "张三", "text": "下午开会"}
	for name, want := range map[string]string{"paths": "a.pptx、b.docx", "to": "张三", "missing": "", "": ""} {
		if got := Arg(name)(args); got != want {
			t.Errorf("summary of %q: %q", name, got)
		}
	}
	if got := d.ConfirmLines(args); !reflect.DeepEqual(got, []string{"**发给**：张三", "**内容**：下午开会"}) {
		t.Errorf("confirm %q", got)
	}
	if (Desc{}).ConfirmLines(args) != nil {
		t.Error("no fields listed means the caller's fallback")
	}
}
