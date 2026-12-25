// access 负责判断用户是否有权在 Web 端打开对话（读取或发送消息）：
//   - Web 对话、定时任务日志与飞书私聊：仅限对话所有者本人；
//   - 飞书群聊：以飞书返回的当前群成员列表为准。
package access

import (
	"context"

	"orvia/internal/auth"
	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

type Conversation = query.Conversation

type Access struct {
	q      *query.Queries
	feishu *feishu.Service
}

func New(pool *db.Pool, f *feishu.Service) *Access { return &Access{q: query.New(pool), feishu: f} }

// Conversation 在用户有权访问时返回该对话，否则返回 nil。
func (a *Access) Conversation(ctx context.Context, u *auth.User, id string) (*Conversation, error) {
	c, err := a.q.ActiveConversation(ctx, id)
	if db.NoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ok, err := a.Can(ctx, u, &c)
	if err != nil || !ok {
		return nil, err
	}
	return &c, nil
}

func (a *Access) Can(ctx context.Context, u *auth.User, c *Conversation) (bool, error) {
	if chat.Kind(c.Kind) != chat.KindFeishuGroup {
		return c.UserID != nil && *c.UserID == u.ID, nil
	}
	if c.ExternalID == nil {
		return false, nil
	}
	openID, err := a.q.FeishuOpenID(ctx, u.ID)
	if db.NoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if members, ok := a.feishu.ChatMembers(ctx, *c.ExternalID); ok {
		return members[openID], nil
	}
	// 缺少群成员读取权限时无法拉取成员列表，回退为“曾在该群内与机器人互动过”。
	return a.q.HasSpokenIn(ctx, query.HasSpokenInParams{ConversationID: c.ID, UserID: u.ID})
}

// Groups 返回当前用户可见的飞书群对话：涵盖机器人所在的全部群聊，无论群内是否已有对话记录。
func (a *Access) Groups(ctx context.Context, u *auth.User) ([]Conversation, error) {
	app, err := a.q.FeishuApp(ctx)
	if err != nil && !db.NoRows(err) {
		return nil, err
	}
	if app.Enabled {
		for _, chat := range a.feishu.BotChats(ctx) {
			chatID := chat.ChatID
			if err := a.q.EnsureGroupConversation(ctx, query.EnsureGroupConversationParams{
				AgentID: app.AgentID, ExternalID: &chatID, Title: db.NilIfEmpty(chat.Name),
			}); err != nil {
				return nil, err
			}
		}
	}

	all, err := a.q.GroupConversations(ctx)
	if err != nil {
		return nil, err
	}
	var visible []Conversation
	for _, c := range all {
		ok, err := a.Can(ctx, u, &c)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		visible = append(visible, c)
	}
	return visible, nil
}
