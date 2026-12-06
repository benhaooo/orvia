package persona

import (
	"cmp"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
)

//go:embed characters/*.json
var files embed.FS

type Persona struct {
	Character string `json:"character"`
	Variant   string `json:"variant"`
}

type character struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Order    int       `json:"order"`
	Variants []variant `json:"variants"`
}

type variant struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var (
	characters []character
	library    json.RawMessage
	etag       string
)

func init() {
	var err error
	if characters, library, err = load(); err != nil {
		panic(err)
	}
	sum := sha256.Sum256(library)
	etag = `"` + hex.EncodeToString(sum[:8]) + `"`
}

func load() ([]character, json.RawMessage, error) {
	entries, err := files.ReadDir("characters")
	if err != nil {
		return nil, nil, err
	}
	type entry struct {
		c   character
		raw json.RawMessage
	}
	list := []entry{}
	seen := map[string]bool{}
	for _, e := range entries {
		raw, err := files.ReadFile(path.Join("characters", e.Name()))
		if err != nil {
			return nil, nil, err
		}
		var c character
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, nil, fmt.Errorf("persona %s: %w", e.Name(), err)
		}
		if c.ID == "" || seen[c.ID] || len(c.Variants) == 0 {
			return nil, nil, fmt.Errorf("persona %s: needs a unique id and at least one variant", e.Name())
		}
		seen[c.ID] = true
		list = append(list, entry{c, raw})
	}
	if len(list) == 0 {
		return nil, nil, fmt.Errorf("persona: no characters")
	}
	slices.SortStableFunc(list, func(a, b entry) int { return cmp.Or(cmp.Compare(a.c.Order, b.c.Order), cmp.Compare(a.c.ID, b.c.ID)) })
	cs := make([]character, len(list))
	raws := make([]json.RawMessage, len(list))
	for i, e := range list {
		cs[i], raws[i] = e.c, e.raw
	}
	lib, err := json.Marshal(raws)
	return cs, lib, err
}

func Library() json.RawMessage { return library }

func Valid(p Persona) bool {
	for _, c := range characters {
		if c.ID == p.Character {
			return slices.ContainsFunc(c.Variants, func(v variant) bool { return v.ID == p.Variant })
		}
	}
	return false
}

// rotation is the order new agents get looks in: every character's first colourway, then every character's
// second, and so on, so agents differ by animal before they differ by colour.
func rotation() []Persona {
	out := []Persona{}
	for i := 0; ; i++ {
		n := len(out)
		for _, c := range characters {
			if i < len(c.Variants) {
				out = append(out, Persona{c.ID, c.Variants[i].ID})
			}
		}
		if len(out) == n {
			return out
		}
	}
}

func Default() Persona { return rotation()[0] }

func Next(used []Persona) Persona {
	looks := rotation()
	for _, p := range looks {
		if !slices.Contains(used, p) {
			return p
		}
	}
	return looks[len(used)%len(looks)]
}

func Parse(raw json.RawMessage) (Persona, bool) {
	var p Persona
	if json.Unmarshal(raw, &p) != nil || !Valid(p) {
		return Persona{}, false
	}
	return p, true
}
