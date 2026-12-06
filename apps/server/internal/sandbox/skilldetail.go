package sandbox

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// maxShownFile is the largest skill file the admin console shows as text.
const maxShownFile = 256 << 10

// SkillFile is a file of a skill.
type SkillFile struct {
	Path string `json:"path"`
	Size int    `json:"size"`
}

// SkillAgent is an agent with the computer switched on, and whether it may use the skill.
type SkillAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on"`
	// All: the agent may use every enabled skill.
	All bool `json:"all"`
}

// SkillUse is a run that read the skill.
type SkillUse struct {
	RunID          string    `json:"runId"`
	ConversationID string    `json:"conversationId"`
	Title          string    `json:"title"`
	User           string    `json:"user"`
	Agent          string    `json:"agent"`
	At             time.Time `json:"at"`
}

// SkillDetail is a skill's page in the admin console.
type SkillDetail struct {
	SkillInfo
	Readme string       `json:"readme"`
	Files  []SkillFile  `json:"fileList"`
	Agent  []SkillAgent `json:"agentList"`
	Recent []SkillUse   `json:"recent"`
}

// mayUse reads agents.skills (null = every enabled skill).
func mayUse(raw json.RawMessage, name string) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return true
	}
	var list []string
	_ = json.Unmarshal(raw, &list)
	return contains(list, name)
}

// skillInfo reads one skill, without its archive.
func (s *Service) skillInfo(ctx context.Context, tenantID, name string) (SkillInfo, error) {
	row, err := s.q.TenantSkill(ctx, query.TenantSkillParams{TenantID: tenantID, Name: name})
	if db.NoRows(err) {
		return SkillInfo{}, apperr.ErrNotFound
	}
	if err != nil {
		return SkillInfo{}, err
	}
	return skillInfoOf(query.TenantSkillsRow(row)), nil
}

// skillFiles reads a skill's files from its archive.
func (s *Service) skillFiles(ctx context.Context, tenantID string, sk SkillInfo) (map[string][]byte, error) {
	out := map[string][]byte{}
	row, err := s.q.SkillArchive(ctx, query.SkillArchiveParams{TenantID: tenantID, Name: sk.Name})
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(row.Archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		rel, ok := cleanPath(h.Name)
		if !ok || h.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		out[rel] = data
	}
	return out, nil
}

// SkillDetail gives a skill's SKILL.md, its files, the agents that may use it and its latest uses.
func (s *Service) SkillDetail(ctx context.Context, tenantID, name string) (*SkillDetail, error) {
	sk, err := s.skillInfo(ctx, tenantID, name)
	if err != nil {
		return nil, err
	}
	files, err := s.skillFiles(ctx, tenantID, sk)
	if err != nil {
		return nil, err
	}
	d := &SkillDetail{SkillInfo: sk, Files: []SkillFile{}, Agent: []SkillAgent{}, Recent: []SkillUse{}}
	for p, data := range files {
		d.Files = append(d.Files, SkillFile{Path: p, Size: len(data)})
	}
	sort.Slice(d.Files, func(i, j int) bool {
		// SKILL.md first, then files at the top before those in folders.
		a, b := d.Files[i].Path, d.Files[j].Path
		if (a == "SKILL.md") != (b == "SKILL.md") {
			return a == "SKILL.md"
		}
		return a < b
	})
	d.Readme = string(files["SKILL.md"])
	agents, err := s.q.ComputerAgents(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for _, a := range agents {
		all := len(a.Skills) == 0 || string(a.Skills) == "null"
		on := mayUse(a.Skills, name)
		d.Agent = append(d.Agent, SkillAgent{ID: a.ID, Name: a.Name, On: on, All: all})
		if on {
			d.Agents++
		}
	}
	// Only this skill's uses: the audit log is read for one name, on its own page.
	if rows, err := s.q.SkillUses(ctx, query.SkillUsesParams{TenantID: tenantID, Names: []string{name}, Days: 30}); err == nil && len(rows) > 0 {
		d.Uses = int(rows[0].Runs)
	}
	uses, err := s.q.RecentSkillUses(ctx, query.RecentSkillUsesParams{TenantID: tenantID, Name: name})
	if err != nil {
		return nil, err
	}
	for _, u := range uses {
		d.Recent = append(d.Recent, SkillUse{RunID: u.RunID, ConversationID: u.ConversationID, Title: u.Title, User: u.UserName,
			Agent: u.AgentName, At: u.CreatedAt})
	}
	return d, nil
}

// SkillFileContent is one file of a skill; Text is empty when it is binary or too large to show.
type SkillFileContent struct {
	Path   string `json:"path"`
	Size   int    `json:"size"`
	Text   string `json:"text"`
	Binary bool   `json:"binary"`
}

func (s *Service) SkillFile(ctx context.Context, tenantID, name, path string) (*SkillFileContent, error) {
	sk, err := s.skillInfo(ctx, tenantID, name)
	if err != nil {
		return nil, err
	}
	files, err := s.skillFiles(ctx, tenantID, sk)
	if err != nil {
		return nil, err
	}
	data, ok := files[path]
	if !ok {
		return nil, apperr.ErrNotFound
	}
	out := &SkillFileContent{Path: path, Size: len(data)}
	switch {
	case !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0:
		out.Binary = true
	case len(data) <= maxShownFile:
		out.Text = string(data)
	}
	return out, nil
}

// SetSkillAgents chooses which agents (among those with the computer on) may use a skill. An agent that could use
// every skill keeps that when chosen, and gets every other skill listed when it is not.
func (s *Service) SetSkillAgents(ctx context.Context, tenantID, name string, agentIDs []string) error {
	if _, err := s.skillInfo(ctx, tenantID, name); err != nil {
		return err
	}
	all, err := s.q.TenantSkills(ctx, tenantID)
	if err != nil {
		return err
	}
	// In one transaction with the agents locked: two admins changing different skills must not undo each other.
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		agents, err := q.LockComputerAgents(ctx, tenantID)
		if err != nil {
			return err
		}
		for _, a := range agents {
			want := contains(agentIDs, a.ID)
			if mayUse(a.Skills, name) == want {
				continue
			}
			var list []string
			if len(a.Skills) == 0 || string(a.Skills) == "null" {
				for _, sk := range all {
					if sk.Name != name {
						list = append(list, sk.Name)
					}
				}
			} else {
				_ = json.Unmarshal(a.Skills, &list)
				kept := []string{}
				for _, n := range list {
					if n != name {
						kept = append(kept, n)
					}
				}
				list = kept
				if want {
					list = append(list, name)
				}
			}
			if list == nil {
				list = []string{}
			}
			raw, _ := json.Marshal(list)
			if err := q.SetAgentSkills(ctx, query.SetAgentSkillsParams{ID: a.ID, TenantID: tenantID, Skills: raw}); err != nil {
				return err
			}
		}
		return nil
	})
}
