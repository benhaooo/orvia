package skills

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/queue"
)

// installed 返回一个装好 names 这些技能的服务。
func installed(t *testing.T, names ...string) (*Service, *db.Pool) {
	t.Helper()
	pool := dbtest.Pool(t)
	jobs, err := queue.New(pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := New(pool, func(context.Context, string, string) (string, error) { return `{"title":"模型写的"}`, nil })
	s.Jobs = jobs.Client
	files := map[string][]byte{}
	for _, n := range names {
		files[n+"/SKILL.md"] = []byte("---\nname: " + n + "\ndescription: about " + n + "\n---\n")
	}
	found, err := findSkills(files, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(t.Context(), "", "upload", "skills.zip", "", found); err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func addAgent(t *testing.T, pool *db.Pool, name, skills string) string {
	t.Helper()
	var id string
	err := pool.QueryRow(t.Context(), `insert into agents (name, system_prompt, persona, computer_enabled, skills) values ($1, 'p', '{}', true, $2::jsonb) returning id`,
		name, skills).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestForAgent(t *testing.T) {
	s, _ := installed(t, "deck", "notes", "off")
	list, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, sk := range list {
		if sk.Name == "off" {
			if err := s.SetEnabled(t.Context(), sk.ID, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	for allowed, want := range map[string][]string{
		"":                       {"deck", "notes"},
		"null":                   {"deck", "notes"},
		`["notes","off","gone"]`: {"notes"},
		"[]":                     nil,
	} {
		usable, err := s.ForAgent(t.Context(), json.RawMessage(allowed))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, u := range usable {
			got = append(got, u.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("agents.skills = %q: %v, want %v", allowed, got, want)
		}
	}
}

func TestSetAgents(t *testing.T) {
	s, pool := installed(t, "deck", "notes")
	all := addAgent(t, pool, "全部", "null")
	some := addAgent(t, pool, "部分", `["deck"]`)

	if err := s.SetAgents(t.Context(), "deck", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAgents(t.Context(), "notes", []string{all, some}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{all, some} {
		var raw string
		if err := pool.QueryRow(t.Context(), `select skills::text from agents where id = $1`, id).Scan(&raw); err != nil || raw != `["notes"]` {
			t.Errorf("skills = %s (%v), want only notes", raw, err)
		}
	}
	if err := s.SetAgents(t.Context(), "gone", nil); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("a skill that is not installed: %v", err)
	}
}

func TestProfileIsWrittenOnce(t *testing.T) {
	s, pool := installed(t, "deck")
	var jobs int
	if err := pool.QueryRow(t.Context(), `select count(*) from river_job where kind = 'skill_profile' and args->>'name' = 'deck'`).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("%d profile jobs after installing (%v)", jobs, err)
	}
	title := func() string {
		t.Helper()
		sk, err := s.info(t.Context(), "deck")
		if err != nil || sk.Profile == nil {
			t.Fatalf("%+v %v", sk, err)
		}
		return sk.Profile.Title
	}
	if err := s.fillProfile(t.Context(), "deck"); err != nil || title() != "模型写的" {
		t.Fatalf("title %q, %v", title(), err)
	}
	if _, err := s.SetProfile(t.Context(), "deck", Profile{Title: "管理员写的"}); err != nil {
		t.Fatal(err)
	}
	if err := s.fillProfile(t.Context(), "deck"); err != nil || title() != "管理员写的" {
		t.Fatalf("title %q, %v", title(), err)
	}
}

func TestDetailCountsUses(t *testing.T) {
	s, pool := installed(t, "deck", "notes")
	agent := addAgent(t, pool, "a", "null")
	_, err := pool.Exec(t.Context(), `with c as (insert into conversations (agent_id, kind, title) values ($1, 'web', '做汇报') returning id),
		u as (insert into users (name) values ('甲') returning id),
		r as (insert into runs (conversation_id, agent_id, user_id, status) select c.id, $1, u.id, 'succeeded' from c, u returning id)
		insert into audit_logs (run_id, agent_id, tool, label, summary, args)
		select r.id, $1::uuid, x.tool, '', '', x.args::jsonb from r, (values
			('view', '{"path":"/skills/deck/SKILL.md"}'), ('bash', '{"command":"python /skills/deck/make.py"}'),
			('search', '{"path":"/skills/notes/SKILL.md"}')) x(tool, args)`, agent)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"deck": 1, "notes": 0} {
		d, err := s.Detail(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if d.Uses != want || len(d.Recent) != want || len(d.Agent) != 1 || !d.Agent[0].On || d.Readme == "" {
			t.Errorf("%s: %+v", name, d)
		}
	}
}
