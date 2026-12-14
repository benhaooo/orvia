package conversations

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/events"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
)

// Service 提供 Web 端视角的对话能力。单条对话的访问权限由调用方校验；仅限所有者的修改操作在此处校验。
type Service struct {
	pool   *db.Pool
	q      *query.Queries
	access *access.Access
}

func New(pool *db.Pool, a *access.Access) *Service {
	return &Service{pool: pool, q: query.New(pool), access: a}
}

type View struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Title     *string    `json:"title"`
	AgentID   string     `json:"agentId"`
	AgentName string     `json:"agentName"`
	UpdatedAt httpx.Time `json:"updatedAt"`
	Running   bool       `json:"running"`
}

func (s *Service) Agents(ctx context.Context, tenantID string) ([]query.AgentSummariesRow, error) {
	return s.q.AgentSummaries(ctx, tenantID)
}

func (s *Service) List(ctx context.Context, u *auth.User) ([]View, error) {
	own, err := s.q.OwnConversations(ctx, &u.ID)
	if err != nil {
		return nil, err
	}
	groups, err := s.access.Groups(ctx, u)
	if err != nil {
		return nil, err
	}
	all := slices.Concat(own, groups)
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

// ownWeb 限制仅对话所有者可重命名或删除自己的 Web 对话（飞书对话属于共享会话并镜像飞书侧状态）。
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

// Remove 仅对用户隐藏对话（软删除），底层记录保留用于审计。
func (s *Service) Remove(ctx context.Context, u *auth.User, id string) error {
	if err := s.ownWeb(ctx, u, id); err != nil {
		return err
	}
	return s.q.DeleteConversation(ctx, id)
}

var errResync = errors.New("snapshot required")

func (s *Service) liveCursor(ctx context.Context, tenantID, conversationID string) (int64, error) {
	return s.q.LatestLiveEventID(ctx, query.LatestLiveEventIDParams{TenantID: tenantID, ConversationID: conversationID})
}

func (s *Service) Events(ctx context.Context, tenantID, conversationID string, after int64) ([]events.UIEvent, error) {
	var list []events.UIEvent
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := query.New(tx)
		if after > 0 {
			retained, err := q.HasLiveCursor(ctx, query.HasLiveCursorParams{TenantID: tenantID, ConversationID: conversationID, ID: after})
			if err != nil {
				return err
			}
			if !retained {
				return errResync
			}
		}
		var err error
		list, err = events.After(ctx, q, tenantID, conversationID, after)
		return err
	})
	return list, err
}
