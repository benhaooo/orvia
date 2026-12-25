package signin

import (
	"context"

	"orvia/internal/platform/db/query"
)

// MergeMember 将源成员的所有资产（会话、消息、run、令牌、定时任务、文件等）迁移至目标成员并删除源账号，必须在事务内调用。
// 用于用户在网页端关联飞书时，合并此前通过飞书机器人自动创建的独立成员账号。
// 新加的表引用 users 时要在这里迁移，否则 TestMergeMovesEveryReference 会失败。
func MergeMember(ctx context.Context, q *query.Queries, fromID, toID string) error {
	steps := []func() error{
		// 飞书账号一人一行，以源成员的为准：目标成员若还有行，是换应用前留下的。令牌属于账号，跟着账号走。
		func() error { return q.DeleteFeishuToken(ctx, toID) },
		func() error { return q.MoveFeishuToken(ctx, query.MoveFeishuTokenParams{FromID: fromID, ToID: toID}) },
		func() error { return q.DeleteFeishuAccount(ctx, toID) },
		func() error {
			return q.MoveFeishuAccount(ctx, query.MoveFeishuAccountParams{FromID: fromID, ToID: toID})
		},
		func() error { return q.MoveOIDCAccount(ctx, query.MoveOIDCAccountParams{FromID: fromID, ToID: toID}) },
		func() error {
			return q.MergeConnectorTokens(ctx, query.MergeConnectorTokensParams{FromID: fromID, ToID: toID})
		},
		func() error {
			return q.MoveConnectorTokens(ctx, query.MoveConnectorTokensParams{FromID: fromID, ToID: toID})
		},
		func() error {
			return q.MoveConversations(ctx, query.MoveConversationsParams{FromID: &fromID, ToID: &toID})
		},
		func() error { return q.MoveRuns(ctx, query.MoveRunsParams{FromID: fromID, ToID: toID}) },
		func() error {
			return q.MoveUserMessages(ctx, query.MoveUserMessagesParams{FromID: fromID, ToID: toID})
		},
		func() error { return q.MoveMessages(ctx, query.MoveMessagesParams{FromID: &fromID, ToID: &toID}) },
		func() error {
			return q.MovePendingActions(ctx, query.MovePendingActionsParams{FromID: fromID, ToID: toID})
		},
		func() error { return q.MoveAuditLogs(ctx, query.MoveAuditLogsParams{FromID: &fromID, ToID: &toID}) },
		func() error {
			return q.MoveScheduledTasks(ctx, query.MoveScheduledTasksParams{FromID: fromID, ToID: toID})
		},
		func() error { return q.MoveFiles(ctx, query.MoveFilesParams{FromID: &fromID, ToID: &toID}) },
		func() error {
			return q.MoveConnectorChecks(ctx, query.MoveConnectorChecksParams{FromID: &fromID, ToID: &toID})
		},
		func() error {
			return q.MoveSkillAuthors(ctx, query.MoveSkillAuthorsParams{FromID: &fromID, ToID: &toID})
		},
		func() error { return q.DeleteAllSessions(ctx, fromID) },
		func() error { return q.DeleteMergedUser(ctx, fromID) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}
