package connectors

import (
	"testing"

	"orvia/internal/platform/db/query"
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
		if got := (&Service{}).tool(l, r, &tools.Context{}, nil, false).Sequential; got != c.want {
			t.Errorf("readOnly=%v confirm=%v: Sequential = %v, want %v", c.readOnly, c.confirm, got, c.want)
		}
	}
}
