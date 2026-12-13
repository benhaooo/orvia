// access 负责判断用户是否有权在 Web 端打开对话（读取或发送消息）：
//   - Web 对话、定时任务日志与飞书私聊：仅限对话所有者本人；
//   - 飞书群聊：以飞书返回的当前群成员列表为准。
package access

import (
	"context"

	"orvia/internal/auth"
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
	c, err := a.q.TenantConversation(ctx, query.TenantConversationParams{ID: id, TenantID: u.TenantID})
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
	if c.Kind != "feishu_group" {
		return c.UserID != nil && *c.UserID == u.ID, nil
	}
	if c.ChannelID == nil || c.ExternalID == nil {
		return false, nil
	}
	m, err := a.q.GroupMember(ctx, query.GroupMemberParams{UserID: u.ID, ChannelID: *c.ChannelID})
	if db.NoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if members, ok := a.feishu.ChatMembers(ctx, m.AppID, *c.ExternalID); ok {
		return members[m.ExternalID], nil
	}
	// 缺少群成员读取权限时无法拉取成员列表，回退为“曾在该群内与机器人互动过”。
	return a.q.HasRunInConversation(ctx, query.HasRunInConversationParams{ConversationID: c.ID, UserID: &u.ID})
}

// Groups 返回当前用户在所属租户下可见的飞书群对话：涵盖机器人所在的全部群聊，无论群内是否已有对话记录。
func (a *Access) Groups(ctx context.Context, u *auth.User) ([]Conversation, error) {
	channels, err := a.q.EnabledTenantFeishuChannels(ctx, u.TenantID)
	if err != nil {
		return nil, err
	}
	for _, ch := range channels {
		for _, chat := range a.feishu.BotChats(ctx, ch.AppID) {
			var title *string
			if chat.Name != "" {
				title = &chat.Name
			}
			chatID := chat.ChatID
			if err := a.q.EnsureGroupConversation(ctx, query.EnsureGroupConversationParams{
				TenantID: ch.TenantID, AgentID: ch.AgentID,
				ChannelID: &ch.ID, ExternalID: &chatID, Title: title,
			}); err != nil {
				return nil, err
			}
		}
	}

	all, err := a.q.GroupConversations(ctx, u.TenantID)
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
		// 兼容早期未保存群名称时落库的群聊记录。
		if c.Title == nil && c.ChannelID != nil && c.ExternalID != nil {
			if ch, err := a.q.ChannelApp(ctx, *c.ChannelID); err == nil {
				if name := a.feishu.ChatName(ctx, ch.AppID, *c.ExternalID); name != "" {
					c.Title = &name
					_ = a.q.SetConversationTitle(ctx, query.SetConversationTitleParams{ID: c.ID, Title: &name})
				}
			}
		}
		visible = append(visible, c)
	}
	return visible, nil
}
