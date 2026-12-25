package conversations

import (
	"strings"
	"testing"

	"orvia/internal/chat"
)

func TestValidUIStates(t *testing.T) {
	many := make([]chat.UIState, maxUIStates+1)
	for i := range many {
		many[i].Values = []byte(`{}`)
	}
	for name, tc := range map[string]struct {
		states []chat.UIState
		want   bool
	}{
		"none":     {nil, true},
		"objects":  {many[:maxUIStates], true},
		"too many": {many, false},
		"missing":  {[]chat.UIState{{Shown: "x"}}, false},
		"null":     {[]chat.UIState{{Values: []byte(`null`)}}, false},
		"too big":  {[]chat.UIState{{Values: []byte(`{}`), Shown: strings.Repeat("x", maxUIStateBytes)}}, false},
	} {
		if got := validUIStates(tc.states); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
