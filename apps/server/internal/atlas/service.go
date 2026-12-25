// atlas 对应管理后台的“全景”视图：统计员工入口来源、智能体触达的资源，以及由 run worker 通过 notify.Activity 推送的实时动态。
package atlas

import (
	"context"
	"encoding/json"

	"orvia/internal/admin"
	"orvia/internal/chat"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

type Service struct {
	q     *query.Queries
	admin *admin.Service
}

func New(pool *db.Pool, a *admin.Service) *Service {
	return &Service{q: query.New(pool), admin: a}
}

type Picture struct {
	Days      int                        `json:"days"`
	Agents    []map[string]any           `json:"agents"`
	Totals    map[string]any             `json:"totals"`
	Entries   []map[string]any           `json:"entries"`
	Resources []Resource                 `json:"resources"`
	People    json.RawMessage            `json:"people"`
	Flows     []query.AtlasFlowsRow      `json:"flows"`
	Names     map[string]string          `json:"names"`
	Replay    map[string]json.RawMessage `json:"replay"`
}

func (s *Service) Picture(ctx context.Context, days int) (*Picture, error) {
	d := int32(days)
	p := &Picture{Days: days, Names: map[string]string{}}
	stats, err := s.q.ToolStats(ctx, d)
	if err != nil {
		return nil, err
	}
	if err := s.agentsAndResources(ctx, p, stats); err != nil {
		return nil, err
	}

	totals, err := s.q.AtlasTotals(ctx, d)
	if err != nil {
		return nil, err
	}
	members, err := s.q.ActiveMembers(ctx)
	if err != nil {
		return nil, err
	}
	if p.People, err = s.q.AtlasPeople(ctx, d); err != nil {
		return nil, err
	}
	if p.Flows, err = s.q.AtlasFlows(ctx, d); err != nil {
		return nil, err
	}
	replayRuns, err := s.q.AtlasReplayRuns(ctx, d)
	if err != nil {
		return nil, err
	}
	replayTools, err := s.q.AtlasReplayTools(ctx, d)
	if err != nil {
		return nil, err
	}
	p.Replay = map[string]json.RawMessage{"runs": replayRuns, "tools": replayTools}
	names, err := s.q.AtlasNames(ctx, d)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		p.Names[n.ID] = n.Name
	}

	var calls int32
	for _, st := range stats {
		calls += st.Calls
	}
	p.Totals = map[string]any{"runs": totals.Runs, "users": totals.Users, "tokens": totals.Tokens, "members": members, "toolCalls": calls}
	for _, e := range Entries {
		var n int32
		for _, f := range p.Flows {
			if chat.Kind(f.Entry) == e.ID {
				n += f.Runs
			}
		}
		p.Entries = append(p.Entries, map[string]any{"id": e.ID, "label": e.Label, "icon": e.Icon, "runs": n})
	}
	return p, nil
}
