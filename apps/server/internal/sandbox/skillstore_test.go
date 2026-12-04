package sandbox

import (
	"context"
	"os"
	"reflect"
	"testing"
)

func TestParseSource(t *testing.T) {
	cases := []struct{ in, owner, repo, ref, path, skill string }{
		{"vercel-labs/agent-skills", "vercel-labs", "agent-skills", "", "", ""},
		{"anthropics/skills/skills/pdf", "anthropics", "skills", "", "skills/pdf", ""},
		{"https://github.com/anthropics/skills", "anthropics", "skills", "", "", ""},
		{"https://github.com/anthropics/skills/tree/main/skills/pdf", "anthropics", "skills", "main", "skills/pdf", ""},
		{"https://github.com/a/b/blob/main/x/SKILL.md", "a", "b", "main", "x", ""},
		{"https://skills.sh/vercel-labs/agent-skills/web-design-guidelines", "vercel-labs", "agent-skills", "", "", "web-design-guidelines"},
		{"github.com/a/b.git", "a", "b", "", "", ""},
	}
	for _, c := range cases {
		s, err := ParseSource(c.in)
		if err != nil || s.Owner != c.owner || s.Repo != c.repo || s.Ref != c.ref || s.Path != c.path || s.Skill != c.skill {
			t.Errorf("%s → %+v %v", c.in, s, err)
		}
	}
	for _, bad := range []string{"", "repo", "https://gitlab.com/a/b", "a b/c", "gitlab.com/a/b"} {
		if _, err := ParseSource(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestFindSkills(t *testing.T) {
	files := map[string][]byte{
		"README.md":                   []byte("x"),
		"skills/deck/SKILL.md":        []byte("---\nname: Deck Maker\ndescription: >\n  Makes decks\n  with care\nlicense: MIT\n---\n# Deck\n"),
		"skills/deck/scripts/make.py": []byte("print(1)"),
		"skills/notes/SKILL.md":       []byte("---\ndescription: Takes notes: carefully\n---\n"),
		"other/SKILL.md":              []byte("no front matter"),
	}
	found, err := findSkills(files, "skills", "")
	if err != nil || len(found) != 2 {
		t.Fatalf("found %+v %v", found, err)
	}
	d := found[0]
	if d.Name != "deck-maker" || d.Description != "Makes decks with care" || d.License != "MIT" || d.Files != 2 {
		t.Errorf("deck: %+v", d)
	}
	if found[1].Name != "notes" || found[1].Description != "Takes notes: carefully" {
		t.Errorf("notes: %+v", found[1])
	}
	only, err := findSkills(files, "", "notes")
	if err != nil || len(only) != 1 || only[0].Name != "notes" {
		t.Errorf("only: %+v %v", only, err)
	}
	archive, err := skillsArchive([]runSkill{{Name: "deck-maker", archive: d.archive}})
	if err != nil || len(archive) == 0 {
		t.Errorf("archive: %v", err)
	}
}

// TestFetchLive downloads real repositories; skipped unless SKILLS_LIVE is set.
func TestFetchLive(t *testing.T) {
	if os.Getenv("SKILLS_LIVE") == "" {
		t.Skip("SKILLS_LIVE not set")
	}
	s := &Service{}
	for _, src := range []string{"vercel-labs/agent-skills", "https://skills.sh/anthropics/skills/pdf"} {
		p, err := ParseSource(src)
		if err != nil {
			t.Fatal(err)
		}
		found, ref, err := s.fetch(context.Background(), p)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		t.Logf("%s @ %s:", src, ref)
		for _, f := range found {
			t.Logf("  %s (%s, %d files, %d KB) license=%q: %.80s", f.Name, f.Path, f.Files, f.Size>>10, f.License, f.Description)
		}
	}
}

func TestLicenseOf(t *testing.T) {
	apache := []byte("                                 Apache License\n                           Version 2.0, January 2004")
	files := map[string][]byte{
		"LICENSE":              []byte("MIT License\n\nCopyright (c) 2026"),
		"skills/a/LICENSE.txt": apache,
		"skills/b/LICENSE.txt": []byte("© 2025 Example, Inc. All rights reserved."),
		"skills/c/SKILL.md":    nil,
	}
	cases := []struct{ declared, dir, want string }{
		{"Complete terms in LICENSE.txt", "skills/a", "Apache-2.0"},
		{"Complete terms in LICENSE.txt", "skills/b", "Complete terms in LICENSE.txt"},
		{"", "skills/c", "MIT"},
		{"Apache-2.0", "skills/c", "Apache-2.0"},
	}
	for _, c := range cases {
		if got := licenseOf(c.declared, files, c.dir); got != c.want {
			t.Errorf("licenseOf(%q, %q) = %q, want %q", c.declared, c.dir, got, c.want)
		}
	}
}

func TestRecommendedSources(t *testing.T) {
	for _, r := range recommended {
		if _, err := ParseSource(r.Source); err != nil || r.Name == "" {
			t.Errorf("recommended %+v: %v", r, err)
		}
		// The written profiles are what the console shows as they are: already within the limits.
		if c, err := r.Profile.Clean(); err != nil || !reflect.DeepEqual(c, r.Profile) || len(c.Examples) < 2 || c.Summary == "" || c.Details == "" {
			t.Errorf("recommended %s: profile %+v cleans to %+v (%v)", r.Name, r.Profile, c, err)
		}
	}
}

func TestProfileClean(t *testing.T) {
	p, err := Profile{Title: "  Word   文档 ", Category: "nope", Icon: "nope", Examples: []string{"", "写周报", "a", "b", "c", "d", "e"}}.Clean()
	if err != nil || p.Title != "Word 文档" || p.Category != "other" || p.Icon != "sparkles" || len(p.Examples) != 5 || p.Examples[0] != "写周报" {
		t.Errorf("clean: %+v %v", p, err)
	}
	if p, _ := (Profile{Title: "表格", Category: "data"}).Clean(); p.Icon != "chart" || p.Examples == nil {
		t.Errorf("icon from category: %+v", p)
	}
	if _, err := (Profile{Title: "  "}).Clean(); err == nil {
		t.Error("empty title accepted")
	}
}

// TestRecommendedLive checks every recommended skill is still where the list says; skipped unless SKILLS_LIVE is set.
func TestRecommendedLive(t *testing.T) {
	if os.Getenv("SKILLS_LIVE") == "" {
		t.Skip("SKILLS_LIVE not set")
	}
	s := &Service{}
	bySource := map[string][]string{}
	for _, r := range recommended {
		bySource[r.Source] = append(bySource[r.Source], r.Name)
	}
	for src, names := range bySource {
		p, _ := ParseSource(src)
		found, ref, err := s.fetch(context.Background(), p)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		for _, n := range names {
			got := pick(found, []string{n})
			if len(got) != 1 {
				t.Errorf("%s @ %s: no skill %q", src, ref, n)
				continue
			}
			t.Logf("%s/%s @ %.7s: %d files, license %s", src, n, ref, got[0].Files, got[0].License)
		}
	}
}
