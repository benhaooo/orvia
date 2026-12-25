package conversations

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/files"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/sandbox"
	"orvia/internal/timeline"
)

// Snapshot 是某一刻的时间线。网页从 Cursor 之后接着接收推送。
type Snapshot struct {
	Items      []timeline.Item         `json:"items"`
	Runs       map[string]timeline.Run `json:"runs"`
	Outputs    []sandbox.LiveOutput    `json:"outputs"`
	Cursor     int64                   `json:"cursor"`
	HasMore    bool                    `json:"hasMore"`
	NextBefore *string                 `json:"nextBefore"`
}

// 同一次读取的各条查询看到的是同一刻的数据，条目和游标才对得上。
var consistentRead = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

// Timeline 返回一页时间线，按 run 分页：最近的 limit 个，或 before 这个 run 之前的 limit 个。
// 没有 run 处理的消息按发送时间插在 run 之间，更早的都在最早的一页。
func (s *Service) Timeline(ctx context.Context, convID string, limit int, before *string) (Snapshot, error) {
	snap := Snapshot{Items: []timeline.Item{}, Runs: map[string]timeline.Run{}, Outputs: []sandbox.LiveOutput{}}
	err := pgx.BeginTxFunc(ctx, s.pool, consistentRead, func(tx pgx.Tx) error {
		q := query.New(tx)
		var err error
		if snap.Cursor, err = q.LatestLiveEventID(ctx, convID); err != nil {
			return err
		}
		page, err := q.TimelineRuns(ctx, query.TimelineRunsParams{ConversationID: convID, Before: before, PageSize: int32(limit + 1)})
		if err != nil {
			return err
		}
		var since *time.Time
		if len(page) > limit {
			page = page[:limit]
			oldest := page[limit-1]
			snap.HasMore, snap.NextBefore, since = true, &oldest.ID, &oldest.StartedAt
		}
		unhandled, err := q.UnhandledMessages(ctx, query.UnhandledMessagesParams{ConversationID: convID, Since: since, Before: before})
		if err != nil {
			return err
		}
		records, err := load(ctx, q, convID, page)
		if err != nil {
			return err
		}
		running, err := q.RunningRun(ctx, convID)
		if err != nil && !db.NoRows(err) {
			return err
		}
		var pushes []timeline.Push
		if err == nil {
			snap.Runs[running.ID] = timeline.NewRun(running)
			if pushes, err = livePushes(ctx, q, running); err != nil {
				return err
			}
			for _, p := range pushes {
				if o, ok := p.(timeline.Outputs); ok {
					snap.Outputs = o.Files
				}
			}
		}
		addUnhandled := func(sentBefore time.Time) error {
			for len(unhandled) > 0 && (sentBefore.IsZero() || unhandled[0].CreatedAt.Before(sentBefore)) {
				item, err := timeline.NewUser(unhandled[0])
				if err != nil {
					return err
				}
				snap.Items, unhandled = append(snap.Items, item), unhandled[1:]
			}
			return nil
		}
		for _, r := range slices.Backward(page) {
			if err := addUnhandled(r.StartedAt); err != nil {
				return err
			}
			items, err := records[r.ID].items()
			if err != nil {
				return err
			}
			if r.ID == running.ID {
				items = timeline.Fill(items, pushes)
			}
			snap.Items = append(snap.Items, items...)
			snap.Runs[r.ID] = timeline.NewRun(r)
		}
		return addUnhandled(time.Time{})
	})
	return snap, err
}

func livePushes(ctx context.Context, q *query.Queries, r query.Run) ([]timeline.Push, error) {
	rows, err := q.PushesOfRun(ctx, query.PushesOfRunParams{ConversationID: r.ConversationID, RunID: &r.ID})
	if err != nil {
		return nil, err
	}
	out := make([]timeline.Push, len(rows))
	for i, row := range rows {
		if out[i], err = timeline.Parse(row.Type, row.Data); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func load(ctx context.Context, q *query.Queries, convID string, page []query.Run) (map[string]*record, error) {
	byRun := make(map[string]*record, len(page))
	p := query.TimelineMessagesParams{ConversationID: convID}
	for _, r := range page {
		p.Ids = append(p.Ids, r.ID)
		byRun[r.ID] = &record{run: r}
	}
	asked, err := q.MessagesOfRuns(ctx, p.Ids)
	if err != nil {
		return nil, err
	}
	for _, m := range asked {
		rec := byRun[*m.RunID]
		rec.asked = append(rec.asked, m)
	}
	messages, err := q.TimelineMessages(ctx, p)
	if err != nil {
		return nil, err
	}
	for _, m := range messages {
		rec := byRun[*m.RunID]
		rec.messages = append(rec.messages, m)
	}
	cards, err := q.TimelineConfirmations(ctx, p.Ids)
	if err != nil {
		return nil, err
	}
	for _, c := range cards {
		rec := byRun[c.RunID]
		rec.cards = append(rec.cards, c)
	}
	delivered, err := q.TimelineFiles(ctx, query.TimelineFilesParams(p))
	if err != nil {
		return nil, err
	}
	for _, f := range delivered {
		rec := byRun[*f.RunID]
		rec.files = append(rec.files, files.File{ID: f.ID, Name: f.Name, MimeType: f.MimeType, Size: f.Size, Version: int(f.Version), Preview: files.PreviewOf(f.Name, f.Size)})
	}
	return byRun, nil
}

var errResync = errors.New("snapshot required")

func (s *Service) liveCursor(ctx context.Context, conversationID string) (int64, error) {
	return s.q.LatestLiveEventID(ctx, conversationID)
}

// pushesAfter 返回 after 之后的推送。after 已经不在缓冲里时返回 errResync。
func (s *Service) pushesAfter(ctx context.Context, conversationID string, after int64) ([]query.PushesAfterRow, error) {
	var list []query.PushesAfterRow
	err := pgx.BeginTxFunc(ctx, s.pool, consistentRead, func(tx pgx.Tx) error {
		q := query.New(tx)
		if after > 0 {
			retained, err := q.HasLiveCursor(ctx, query.HasLiveCursorParams{ConversationID: conversationID, ID: after})
			if err != nil {
				return err
			}
			if !retained {
				return errResync
			}
		}
		var err error
		list, err = q.PushesAfter(ctx, query.PushesAfterParams{ConversationID: conversationID, ID: after})
		return err
	})
	return list, err
}
