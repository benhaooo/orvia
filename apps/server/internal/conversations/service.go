// Package conversations is the employee-facing web API: agents to talk to, conversations, the live event stream,
// sending, stop and confirm.
package conversations

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"orvia/internal/access"
	"orvia/internal/agent"
	"orvia/internal/auth"
	"orvia/internal/events"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
)

// Service is conversations as the web sees them. Access to one conversation is checked by the caller; owner-only
// changes are checked here.
type Service struct {
	q      *query.Queries
	access *access.Access
}

func New(pool *db.Pool, a *access.Access) *Service { return &Service{q: query.New(pool), access: a} }

// View is a conversation in the list.
type View struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Title     *string    `json:"title"`
	AgentID   string     `json:"agentId"`
	AgentName string     `json:"agentName"`
	UpdatedAt httpx.Time `json:"updatedAt"`
	Running   bool       `json:"running"`
}

// Agents the user can start a conversation with.
func (s *Service) Agents(ctx context.Context, tenantID string) ([]query.AgentSummariesRow, error) {
	return s.q.AgentSummaries(ctx, tenantID)
}

// List is the user's web conversations, task logs and Feishu direct chat with the bot, plus the Feishu groups they
// belong to, most recent first.
func (s *Service) List(ctx context.Context, u *auth.User) ([]View, error) {
	own, err := s.q.OwnConversations(ctx, &u.ID)
	if err != nil {
		return nil, err
	}
	groups, err := s.access.Groups(ctx, u)
	if err != nil {
		return nil, err
	}
	all := append(own, groups...)
	if len(all) == 0 {
		return []View{}, nil
	}
	agents, err := s.q.AgentSummaries(ctx, u.TenantID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	ids := make([]string, len(all))
	for i, c := range all {
		ids[i] = c.ID
	}
	busyIDs, err := s.q.BusyConversations(ctx, ids)
	if err != nil {
		return nil, err
	}
	busy := map[string]bool{}
	for _, id := range busyIDs {
		busy[id] = true
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].UpdatedAt.After(all[j].UpdatedAt) })
	out := make([]View, len(all))
	for i, c := range all {
		out[i] = View{ID: c.ID, Kind: c.Kind, Title: c.Title, AgentID: c.AgentID, AgentName: names[c.AgentID], UpdatedAt: httpx.Time{Time: c.UpdatedAt}, Running: busy[c.ID]}
	}
	return out, nil
}

// Create starts a web conversation with the given agent (default: the tenant's first).
func (s *Service) Create(ctx context.Context, u *auth.User, agentID string) (*View, error) {
	noAgent := apperr.Invalidf("没有可用的智能体")
	var ag query.TenantAgentRow
	var err error
	if agentID != "" {
		if !httpx.IsUUID(agentID) {
			return nil, noAgent
		}
		ag, err = s.q.TenantAgent(ctx, query.TenantAgentParams{ID: agentID, TenantID: u.TenantID})
	} else {
		var first query.FirstAgentRow
		first, err = s.q.FirstAgent(ctx, u.TenantID)
		ag = query.TenantAgentRow(first)
	}
	if db.NoRows(err) {
		return nil, noAgent
	}
	if err != nil {
		return nil, err
	}
	c, err := s.q.CreateConversation(ctx, query.CreateConversationParams{TenantID: u.TenantID, AgentID: ag.ID, Kind: "web", UserID: &u.ID})
	if err != nil {
		return nil, err
	}
	return &View{ID: c.ID, Kind: c.Kind, Title: c.Title, AgentID: ag.ID, AgentName: ag.Name, UpdatedAt: httpx.Time{Time: c.UpdatedAt}}, nil
}

// ownWeb: rename and delete apply only to the owner's web conversations (Feishu chats are shared and mirror Feishu).
func (s *Service) ownWeb(ctx context.Context, u *auth.User, id string) error {
	_, err := s.q.OwnWebConversation(ctx, query.OwnWebConversationParams{ID: id, UserID: &u.ID})
	if db.NoRows(err) {
		return apperr.ErrNotFound
	}
	return err
}

func (s *Service) Rename(ctx context.Context, u *auth.User, id, title string) error {
	t := []rune(strings.TrimSpace(title))
	if len(t) == 0 {
		return apperr.Invalidf("标题不能为空")
	}
	if err := s.ownWeb(ctx, u, id); err != nil {
		return err
	}
	name := string(t[:min(len(t), 80)])
	return s.q.SetConversationTitle(ctx, query.SetConversationTitleParams{ID: id, Title: &name})
}

// Remove hides a conversation from the user; it is kept for audit.
func (s *Service) Remove(ctx context.Context, u *auth.User, id string) error {
	if err := s.ownWeb(ctx, u, id); err != nil {
		return err
	}
	return s.q.DeleteConversation(ctx, id)
}

// ToolOutput is the full output of one tool call (the live stream carries a shortened copy).
func (s *Service) ToolOutput(ctx context.Context, conversationID, callID string) (string, error) {
	data, err := s.q.ToolResult(ctx, query.ToolResultParams{ConversationID: conversationID, CallID: callID})
	if db.NoRows(err) {
		return "", apperr.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	var m agent.Message
	if err := json.Unmarshal(data, &m); err != nil {
		return "", err
	}
	return m.ResultText(), nil
}

// Events are the conversation's stored UI events after an id.
func (s *Service) Events(ctx context.Context, conversationID string, after int64) ([]events.UIEvent, error) {
	return events.After(ctx, s.q, conversationID, after)
}
