package persona

import (
	"encoding/json"
	"testing"
)

func TestLibraryLoads(t *testing.T) {
	var list []map[string]any
	if err := json.Unmarshal(Library(), &list); err != nil || len(list) == 0 {
		t.Fatalf("library: %v, %d entries", err, len(list))
	}
	for _, c := range list {
		for _, k := range []string{"palette", "roles", "sprites", "anchors", "frame"} {
			if c[k] == nil {
				t.Errorf("%v has no %s", c["id"], k)
			}
		}
	}
}

func TestValid(t *testing.T) {
	for _, p := range []Persona{{"cat", "orange"}, {"owl", "snowy"}, {"panda", "brown"}, {"penguin", "rockhopper"}, {"rabbit", "spotted"}, {"fox", "arctic"}} {
		if !Valid(p) {
			t.Errorf("%v should be valid", p)
		}
	}
	for _, p := range []Persona{{"cat", "purple"}, {"dragon", "orange"}, {}} {
		if Valid(p) {
			t.Errorf("%v should not be valid", p)
		}
	}
}

func TestNext(t *testing.T) {
	looks := rotation()
	if got := Next(nil); got != looks[0] {
		t.Errorf("first agent: got %v, want %v", got, looks[0])
	}
	second := Next([]Persona{looks[0]})
	if len(characters) > 1 && second.Character == looks[0].Character {
		t.Errorf("second agent should get another animal, got %v", second)
	}
	// Every look taken: go round again.
	if got := Next(looks); got != looks[0] {
		t.Errorf("all taken: got %v, want %v", got, looks[0])
	}
}

func TestParse(t *testing.T) {
	if p, ok := Parse(json.RawMessage(`{"character":"cat","variant":"gray"}`)); !ok || p.Variant != "gray" {
		t.Errorf("got %v %v", p, ok)
	}
	for _, raw := range []string{`null`, `{}`, `{"character":"cat","variant":"nope"}`, `not json`} {
		if _, ok := Parse(json.RawMessage(raw)); ok {
			t.Errorf("%s should not parse", raw)
		}
	}
}
