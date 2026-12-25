package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

const maxShownFile = 256 << 10

type File struct {
	Path string `json:"path"`
	Size int    `json:"size"`
}

type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on"`
	All  bool   `json:"all"`
}

type Use struct {
	RunID          string    `json:"runId"`
	ConversationID string    `json:"conversationId"`
	Title          string    `json:"title"`
	User           string    `json:"user"`
	Agent          string    `json:"agent"`
	At             time.Time `json:"at"`
}

type Detail struct {
	Info
	Readme string  `json:"readme"`
	Files  []File  `json:"fileList"`
	Agent  []Agent `json:"agentList"`
	Recent []Use   `json:"recent"`
}

func (s *Service) info(ctx context.Context, name string) (Info, error) {
	row, err := s.q.SkillByName(ctx, name)
	if db.NoRows(err) {
		return Info{}, apperr.ErrNotFound
	}
	if err != nil {
		return Info{}, err
	}
	return infoOf(query.SkillsRow(row)), nil
}

func (s *Service) files(ctx context.Context, name string) (map[string][]byte, error) {
	archive, err := s.q.SkillArchive(ctx, name)
	if db.NoRows(err) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	err = unpack(archive, func(path string, _ int64, data []byte) error {
		out[path] = data
		return nil
	})
	return out, err
}

func (s *Service) Detail(ctx context.Context, name string) (*Detail, error) {
	sk, err := s.info(ctx, name)
	if err != nil {
		return nil, err
	}
	files, err := s.files(ctx, name)
	if err != nil {
		return nil, err
	}
	d := &Detail{Info: sk, Files: []File{}, Agent: []Agent{}, Recent: []Use{}}
	for p, data := range files {
		d.Files = append(d.Files, File{Path: p, Size: len(data)})
	}
	sort.Slice(d.Files, func(i, j int) bool {
		a, b := d.Files[i].Path, d.Files[j].Path
		if (a == "SKILL.md") != (b == "SKILL.md") {
			return a == "SKILL.md"
		}
		return a < b
	})
	d.Readme = string(files["SKILL.md"])
	agents, err := s.q.ComputerAgents(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range agents {
		_, all := allowList(a.Skills)
		on := mayUse(a.Skills, name)
		d.Agent = append(d.Agent, Agent{ID: a.ID, Name: a.Name, On: on, All: all})
		if on {
			d.Agents++
		}
	}
	if rows, err := s.q.SkillUses(ctx, query.SkillUsesParams{Names: []string{name}, Days: 30}); err == nil && len(rows) > 0 {
		d.Uses = int(rows[0].Runs)
	}
	uses, err := s.q.RecentSkillUses(ctx, name)
	if err != nil {
		return nil, err
	}
	for _, u := range uses {
		d.Recent = append(d.Recent, Use{
			RunID: u.RunID, ConversationID: u.ConversationID, Title: u.Title, User: u.UserName,
			Agent: u.AgentName, At: u.CreatedAt,
		})
	}
	return d, nil
}

// FileContent 表示技能包内的单个文件；当文件为二进制或体积超过展示上限时，Text 为空。
type FileContent struct {
	Path   string `json:"path"`
	Size   int    `json:"size"`
	Text   string `json:"text"`
	Binary bool   `json:"binary"`
}

func (s *Service) File(ctx context.Context, name, path string) (*FileContent, error) {
	files, err := s.files(ctx, name)
	if err != nil {
		return nil, err
	}
	data, ok := files[path]
	if !ok {
		return nil, apperr.ErrNotFound
	}
	out := &FileContent{Path: path, Size: len(data)}
	switch {
	case !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0:
		out.Binary = true
	case len(data) <= maxShownFile:
		out.Text = string(data)
	}
	return out, nil
}

// SetAgents 设置哪些已开启电脑能力的智能体可以使用指定技能。
// 原本配置为“全部技能（null）”的智能体若被选中则继续保持 null，若被取消则展开并写入除当前技能外的其他全部技能。
func (s *Service) SetAgents(ctx context.Context, name string, agentIDs []string) error {
	if _, err := s.info(ctx, name); err != nil {
		return err
	}
	all, err := s.q.Skills(ctx)
	if err != nil {
		return err
	}
	// 在同一事务内锁定智能体行更新，防止两个管理员同时修改不同技能权限时互相覆盖。
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		agents, err := q.LockComputerAgents(ctx)
		if err != nil {
			return err
		}
		for _, a := range agents {
			want := slices.Contains(agentIDs, a.ID)
			if mayUse(a.Skills, name) == want {
				continue
			}
			names, unlimited := allowList(a.Skills)
			if unlimited {
				names = make([]string, len(all))
				for i, sk := range all {
					names[i] = sk.Name
				}
			}
			// 存成空数组而不是 null：null 表示能用全部技能。
			list := []string{}
			for _, n := range names {
				if n != name {
					list = append(list, n)
				}
			}
			if want {
				list = append(list, name)
			}
			raw, _ := json.Marshal(list)
			if err := q.SetAgentSkills(ctx, query.SetAgentSkillsParams{ID: a.ID, Skills: raw}); err != nil {
				return err
			}
		}
		return nil
	})
}
