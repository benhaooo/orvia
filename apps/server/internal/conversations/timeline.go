package conversations

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/jackc/pgx/v5"

	"orvia/internal/actions"
	"orvia/internal/events"
	"orvia/internal/files"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/runs"
	"orvia/internal/sandbox"
)

func (s *Service) Timeline(ctx context.Context, tenantID, convID string, limit int, before *string) (TimelineSnapshot, error) {
	snap := TimelineSnapshot{Items: []TimelineItem{}, Open: []string{}, Runs: map[string]runTimes{}, LiveOutputsByRun: map[string][]sandbox.LiveOutput{}}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		q := query.New(tx)
		cursor, err := q.LatestLiveEventID(ctx, query.LatestLiveEventIDParams{TenantID: tenantID, ConversationID: convID})
		if err != nil {
			return err
		}
		snap.LiveCursor = cursor
		roots, err := q.TimelineRoots(ctx, query.TimelineRootsParams{TenantID: tenantID, ConversationID: convID, Before: before, PageSize: int32(limit + 1)})
		if err != nil {
			return err
		}
		if len(roots) > limit {
			roots = roots[:limit]
			snap.HasMore = true
			snap.NextBefore = &roots[limit-1].ID
		}
		p := query.TimelineMessagesParams{TenantID: tenantID, ConversationID: convID}
		projections := make(map[string]*runProjection, len(roots))
		for _, r := range roots {
			p.Ids = append(p.Ids, r.ID)
			projections[r.ID] = &runProjection{id: r.ID, tools: map[string]*toolItem{}}
			snap.Runs[r.ID] = runTimes{httpx.TimePtr(r.StartedAt), httpx.TimePtr(r.FinishedAt)}
		}
		if err := loadFacts(ctx, q, p, projections); err != nil {
			return err
		}
		open, err := q.TimelineOpen(ctx, query.TimelineOpenParams{TenantID: tenantID, ConversationID: convID})
		if err != nil {
			return err
		}
		live := query.LiveEventsForRunsParams{TenantID: tenantID, ConversationID: convID}
		for _, r := range open {
			snap.Open = append(snap.Open, r.ID)
			snap.Runs[r.ID] = runTimes{Start: httpx.TimePtr(r.StartedAt)}
			if runs.Status(r.Status) == runs.StatusRunning {
				live.Ids = append(live.Ids, r.ID)
			}
		}
		for _, r := range roots {
			if err := projections[r.ID].messages(r); err != nil {
				return err
			}
		}
		rows, err := q.LiveEventsForRuns(ctx, live)
		if err != nil {
			return err
		}
		for _, e := range rows {
			id := *e.RunID
			if e.Type == "outputs" {
				var data events.OutputsData
				if err := json.Unmarshal(e.Data, &data); err != nil {
					return err
				}
				if len(data.Files) > 0 {
					snap.LiveOutputsByRun[id] = data.Files
				} else {
					delete(snap.LiveOutputsByRun, id)
				}
			} else if proj := projections[id]; proj != nil {
				if err := proj.applyLive(e); err != nil {
					return err
				}
			}
		}
		for _, r := range slices.Backward(roots) {
			snap.Items = append(snap.Items, projections[r.ID].finish(r)...)
		}
		return nil
	})
	return snap, err
}

func loadFacts(ctx context.Context, q *query.Queries, p query.TimelineMessagesParams, byRun map[string]*runProjection) error {
	if len(p.Ids) == 0 {
		return nil
	}
	merged, err := q.TimelineMerged(ctx, query.TimelineMergedParams(p))
	if err != nil {
		return err
	}
	for _, r := range merged {
		proj := byRun[*r.MergedInto]
		proj.merged = append(proj.merged, r)
	}
	messages, err := q.TimelineMessages(ctx, p)
	if err != nil {
		return err
	}
	for _, m := range messages {
		proj := byRun[*m.RunID]
		proj.rows = append(proj.rows, m)
	}
	cards, err := q.TimelineActions(ctx, query.TimelineActionsParams{TenantID: p.TenantID, Ids: p.Ids})
	if err != nil {
		return err
	}
	for _, row := range cards {
		var shown actions.Shown
		if len(row.Shown) > 0 {
			if err := json.Unmarshal(row.Shown, &shown); err != nil {
				return err
			}
		}
		card := confirmItem{itemBase{"confirm", "action-" + row.ID}, actions.ConfirmState{ActionID: row.ID, Title: shown.Title, Body: shown.Body, Status: actions.Status(row.Status)}}
		if row.Detail != nil {
			card.Detail = *row.Detail
		}
		proj := byRun[*row.RunID]
		proj.cards = append(proj.cards, anchoredCard{row.ToolCallID, card})
	}
	delivered, err := q.TimelineFiles(ctx, query.TimelineFilesParams(p))
	if err != nil {
		return err
	}
	for _, f := range delivered {
		proj := byRun[*f.RunID]
		proj.files = append(proj.files, files.File{ID: f.ID, Name: f.Name, MimeType: f.MimeType, Size: f.Size, Version: int(f.Version), Preview: files.PreviewOf(f.Name, f.Size)})
	}
	return nil
}
