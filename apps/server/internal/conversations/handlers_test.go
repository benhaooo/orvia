package conversations

import (
	"strings"
	"testing"

	"orvia/internal/runs"
)

func TestValidUIStates(t *testing.T) {
	many := make([]runs.UIState, maxUIStates+1)
	for i := range many {
		many[i].Values = []byte(`{}`)
	}
	for name, tc := range map[string]struct {
		states []runs.UIState
		want   bool
	}{
		"none":     {nil, true},
		"objects":  {many[:maxUIStates], true},
		"too many": {many, false},
		"missing":  {[]runs.UIState{{Shown: "x"}}, false},
		"null":     {[]runs.UIState{{Values: []byte(`null`)}}, false},
		"too big":  {[]runs.UIState{{Values: []byte(`{}`), Shown: strings.Repeat("x", maxUIStateBytes)}}, false},
	} {
		if got := validUIStates(tc.states); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
