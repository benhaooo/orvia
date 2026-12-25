package connectors

import (
	"testing"

	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tooldesc"
	"orvia/internal/tools"
)

// 串行只看是否只读：关掉确认的写工具仍串行，打开确认的只读工具可以并发。
func TestToolSequentialFollowsReadOnly(t *testing.T) {
	l := &liveConnector{c: query.Connector{Name: "CRM"}}
	for _, c := range []struct {
		readOnly, confirm, want bool
	}{
		{readOnly: false, confirm: false, want: true},
		{readOnly: false, confirm: true, want: true},
		{readOnly: true, confirm: true, want: false},
		{readOnly: true, confirm: false, want: false},
	} {
		r := query.RunConnectorToolsRow{Name: "t", Key: "crm__t", Label: "t", ReadOnly: c.readOnly, Confirm: c.confirm}
		if got := (&Service{}).tool(l, r, &tools.Context{}, nil).Sequential; got != c.want {
			t.Errorf("readOnly=%v confirm=%v: Sequential = %v, want %v", c.readOnly, c.confirm, got, c.want)
		}
	}
}

func TestToolKind(t *testing.T) {
	for _, c := range []struct {
		name     string
		readOnly bool
		meta     string
		want     tooldesc.Kind
	}{
		{"create_order", false, `{"kind": "deliver", "summary": "id"}`, tooldesc.KindDeliver},
		{"send_mail", false, `{}`, tooldesc.KindSend},
		{"update_order", false, `{}`, tooldesc.KindWrite},
		{"list_orders", false, `{}`, tooldesc.KindSearch},
		// 只读的工具不看名字。
		{"list_messages", true, `{}`, tooldesc.KindSearch},
	} {
		l := &liveConnector{c: query.Connector{ID: "id", Name: "ERP"}}
		got := (&Service{}).tool(l, query.RunConnectorToolsRow{Name: c.name, Label: "工具", ReadOnly: c.readOnly, Meta: []byte(c.meta)}, &tools.Context{}, nil)
		if got.Kind != c.want || got.Label != "ERP · 工具" || *got.ConnectorID != "id" {
			t.Errorf("%s: %+v", c.name, got)
		}
		if s := got.Summary(map[string]any{"id": "S01"}); s != map[bool]string{true: "S01"}[c.want == tooldesc.KindDeliver] {
			t.Errorf("%s: summary %q", c.name, s)
		}
	}
}
