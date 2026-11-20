// Package access decides who may open a conversation on the web (read it, post to it):
//   - web conversations, task logs and Feishu direct chats: their owner;
//   - Feishu group chats: current members of the group, as Feishu reports them.
package access

import (
	"context"

	"orvia/internal/auth"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// Conversation is a row of conversations.
type Conversation = query.Conversation

type Access struct {
	q      *query.Queries
	feishu *feishu.Service
}

func New(pool *db.Pool, f *feishu.Service) *Access { return &Access{q: query.New(pool), feishu: f} }

// Conversation is the conversation if the user may open it, else nil.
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
	// Member list unavailable (missing permission): fall back to "has talked to the bot in this group".
	return a.q.HasRunInConversation(ctx, query.HasRunInConversationParams{ConversationID: c.ID, UserID: &u.ID})
}

// Groups are the tenant's Feishu group conversations this user can see: every group the bot is in, whether or not
// anyone has talked to it there yet.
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
			if err := a.q.EnsureGroupConversation(ctx, query.EnsureGroupConversationParams{TenantID: ch.TenantID, AgentID: ch.AgentID,
				ChannelID: &ch.ID, ExternalID: &chatID, Title: title}); err != nil {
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
		// Groups recorded before we stored their names.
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
