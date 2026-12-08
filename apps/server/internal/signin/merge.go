package signin

import (
	"context"

	"orvia/internal/platform/db/query"
)

// MergeMember moves everything of one member (conversations, runs, tokens, tasks, files…) onto another and deletes
// the first. Run it inside a transaction. Used when someone links from the web a Feishu account that the bot had
// already given a member of its own.
func MergeMember(ctx context.Context, q *query.Queries, fromID, toID string) error {
	steps := []func() error{
		func() error { return q.MergeUserTokens(ctx, query.MergeUserTokensParams{FromID: fromID, ToID: toID}) },
		func() error { return q.MoveUserTokens(ctx, query.MoveUserTokensParams{FromID: fromID, ToID: toID}) },
		func() error {
			return q.MergeConnectorTokens(ctx, query.MergeConnectorTokensParams{FromID: fromID, ToID: toID})
		},
		func() error {
			return q.MoveConnectorTokens(ctx, query.MoveConnectorTokensParams{FromID: fromID, ToID: toID})
		},
		func() error { return q.MoveIdentities(ctx, query.MoveIdentitiesParams{FromID: fromID, ToID: toID}) },
		func() error {
			return q.MoveConversations(ctx, query.MoveConversationsParams{FromID: &fromID, ToID: &toID})
		},
		func() error { return q.MoveRuns(ctx, query.MoveRunsParams{FromID: &fromID, ToID: &toID}) },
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
		func() error {
			return q.MoveConnectorAccess(ctx, query.MoveConnectorAccessParams{FromID: fromID, ToID: toID})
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
