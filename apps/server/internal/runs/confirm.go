package runs

import (
	"context"

	"github.com/jackc/pgx/v5"

	"orvia/internal/agent"
	"orvia/internal/confirmations"
	"orvia/internal/platform/db/query"
	"orvia/internal/timeline"
)

// confirm 用一张确认卡片问员工，实现 agent.ConfirmFunc。
func (w *Worker) confirm(ctx context.Context, r *run, c agent.Confirmation, sink Sink) (report func(int, bool, string), refusal string, err error) {
	items := make([]confirmations.Item, len(c.Calls))
	for i, call := range c.Calls {
		items[i] = confirmations.Item{CallID: call.ID, Title: call.Title, Body: call.Body}
	}
	asked, err := w.Confirmations.Ask(ctx, confirmations.Request{RunID: r.ID, AfterCallID: c.AfterCallID, Items: items, Present: sink})
	if err != nil {
		return nil, "", err
	}
	switch asked.Status() {
	case confirmations.StatusConfirmed:
		// 执行结果不随停止取消，否则卡片会一直停在「正在执行」。
		bg := context.WithoutCancel(ctx)
		return func(i int, ok bool, shown string) { asked.Report(bg, i, ok, shown) }, "", nil
	case confirmations.StatusExpired:
		return nil, "员工 10 分钟内没有确认，没有执行。", nil
	default:
		return nil, "员工没有同意，没有执行。", nil
	}
}

// cancelCards 取消还在等员工决定的卡片：进程被强制结束时，等待的 worker 已经不在了。
func (r *run) cancelCards(ctx context.Context, tx pgx.Tx) error {
	rows, err := query.New(tx).CancelConfirmations(ctx, r.ID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		c, err := confirmations.CardOf(row.ID, row.Status, row.Items)
		if err != nil {
			return err
		}
		if err := r.emit(ctx, tx, timeline.Put{Item: timeline.NewConfirm(r.ID, c)}); err != nil {
			return err
		}
	}
	return nil
}
