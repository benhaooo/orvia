// Package atlas is the admin "全景" view: who comes in where, which resources the agent reaches for them, and a live
// feed of activity (published by the run worker on notify.Activity).
package atlas

import (
	"context"
	"encoding/json"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/tools"
)

type Service struct {
	q *query.Queries
}

func New(pool *db.Pool) *Service { return &Service{q: query.New(pool)} }

// Picture is the atlas over a period, plus the recent activity to replay.
type Picture struct {
	Days       int                        `json:"days"`
	Agents     []map[string]any           `json:"agents"`
	Totals     map[string]any             `json:"totals"`
	Entries    []map[string]any           `json:"entries"`
	Resources  []map[string]any           `json:"resources"`
	People     json.RawMessage            `json:"people"`
	Flows      []query.AtlasFlowsRow      `json:"flows"`
	Names      map[string]string          `json:"names"`
	ToolLabels map[string]string          `json:"toolLabels"`
	Replay     map[string]json.RawMessage `json:"replay"`
}

func (s *Service) Picture(ctx context.Context, tenantID string, days int) (*Picture, error) {
	d := int32(days)
	agents, err := s.q.Agents(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	p := &Picture{Days: days, Names: map[string]string{}, ToolLabels: map[string]string{}}
	enabled := map[string]bool{}
	for _, a := range agents {
		var names []string
		_ = json.Unmarshal(a.Tools, &names)
		for _, x := range names {
			enabled[x] = true
		}
		p.Agents = append(p.Agents, map[string]any{"id": a.ID, "name": a.Name, "tools": len(names)})
	}

	totals, err := s.q.AtlasTotals(ctx, query.AtlasTotalsParams{TenantID: tenantID, Days: d})
	if err != nil {
		return nil, err
	}
	members, err := s.q.ActiveMembers(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	stats, err := s.q.ToolStats(ctx, query.ToolStatsParams{TenantID: tenantID, Days: d})
	if err != nil {
		return nil, err
	}
	if p.People, err = s.q.AtlasPeople(ctx, query.AtlasPeopleParams{TenantID: tenantID, Days: d}); err != nil {
		return nil, err
	}
	if p.Flows, err = s.q.AtlasFlows(ctx, query.AtlasFlowsParams{TenantID: tenantID, Days: d}); err != nil {
		return nil, err
	}
	replayRuns, err := s.q.AtlasReplayRuns(ctx, query.AtlasReplayRunsParams{TenantID: tenantID, Days: d})
	if err != nil {
		return nil, err
	}
	replayTools, err := s.q.AtlasReplayTools(ctx, query.AtlasReplayToolsParams{TenantID: tenantID, Days: d})
	if err != nil {
		return nil, err
	}
	p.Replay = map[string]json.RawMessage{"runs": replayRuns, "tools": replayTools}
	names, err := s.q.AtlasNames(ctx, query.AtlasNamesParams{TenantID: tenantID, Days: d})
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		p.Names[n.ID] = n.Name
	}
	for _, x := range tools.Catalog {
		p.ToolLabels[x.Name] = x.Label
	}

	stat := map[string]query.ToolStatsRow{}
	var calls int32
	for _, st := range stats {
		stat[st.Tool] = st
		calls += st.Calls
	}
	p.Totals = map[string]any{"runs": totals.Runs, "users": totals.Users, "tokens": totals.Tokens, "members": members, "toolCalls": calls}
	for _, e := range Entries {
		var n int32
		for _, f := range p.Flows {
			if f.Entry == e.ID {
				n += f.Runs
			}
		}
		p.Entries = append(p.Entries, map[string]any{"id": e.ID, "label": e.Label, "icon": e.Icon, "runs": n})
	}
	for _, res := range Resources {
		connected := false
		var c, errs int32
		ts := make([]map[string]any, len(res.Tools))
		for j, x := range res.Tools {
			connected = connected || enabled[x]
			c += stat[x].Calls
			errs += stat[x].Errors
			ts[j] = map[string]any{"name": x, "label": tools.Label(x), "enabled": enabled[x], "calls": stat[x].Calls, "errors": stat[x].Errors}
		}
		m := map[string]any{"id": res.ID, "label": res.Label, "description": res.Description, "icon": res.Icon, "tools": res.Tools,
			"connected": connected, "calls": c, "errors": errs, "toolStats": ts}
		if res.Identity != "" {
			m["identity"] = res.Identity
		}
		p.Resources = append(p.Resources, m)
	}
	return p, nil
}
