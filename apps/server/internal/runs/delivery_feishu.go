package runs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/feishu"
	"orvia/internal/platform/db/query"
)

// FeishuReplyArgs 是飞书对话一次 run 的最终交付：先定稿回复卡片，再按顺序回复成品文件。
type FeishuReplyArgs struct {
	RunID string `json:"runId"`
	// 发占位卡片的应用；到交付时已换成别的应用，就不再交付。
	AppID string `json:"appId"`
	// ReplyTo 是员工发来的消息；CardID 是执行时发出的占位卡片，为空表示没发出去，改为回复一张新卡片。
	ReplyTo string         `json:"replyTo"`
	CardID  string         `json:"cardId,omitempty"`
	Text    string         `json:"text"`
	Error   bool           `json:"error,omitempty"`
	Files   []DeliveryFile `json:"files,omitempty"`
}

func (FeishuReplyArgs) Kind() string                 { return "feishu_reply" }
func (FeishuReplyArgs) InsertOpts() river.InsertOpts { return deliveryOpts }

type FeishuReplyWorker struct {
	river.WorkerDefaults[FeishuReplyArgs]
	Feishu  feishuSender
	Queries *query.Queries
}

func (w *FeishuReplyWorker) Timeout(*river.Job[FeishuReplyArgs]) time.Duration {
	return deliveryTimeout
}

func (w *FeishuReplyWorker) NextRetry(job *river.Job[FeishuReplyArgs]) time.Time {
	return deliveryRetry(job.Attempt)
}

// 最终失败时员工在飞书里只看到停在半截的占位卡片（或什么都没有），完整回复仍在网页对话里。
func (w *FeishuReplyWorker) Work(ctx context.Context, job *river.Job[FeishuReplyArgs]) error {
	retry, err := try(job.JobRow, func() error { return w.deliver(ctx, job.Args) })
	if retry || err == nil {
		return err
	}
	return undelivered(ctx, w.Queries, job.Args.RunID, "回复没能发到飞书", err)
}

func (w *FeishuReplyWorker) deliver(ctx context.Context, a FeishuReplyArgs) error {
	// 要回复的消息和要修改的卡片都属于原来的应用。
	if a.AppID != w.Feishu.AppID() {
		return feishu.ErrAppChanged
	}
	if err := w.card(ctx, a); err != nil {
		return err
	}
	for i, f := range a.Files {
		data, err := fileContent(ctx, w.Queries, f.ID)
		if err == nil {
			err = w.Feishu.ReplyFile(ctx, a.ReplyTo, f.Name, data, msgUUID(a.RunID, fmt.Sprintf("file%d", i)))
		}
		if err == nil {
			continue
		}
		if !permanent(err) {
			return err
		}
		slog.Warn("send file", "run", a.RunID, "file", f.Name, "err", err)
		note := feishu.ReplyCard(feishu.ReplyCardState{Text: "文件「" + f.Name + "」没能发出来，可以在网页的对话里下载。", Error: true})
		if _, err := w.Feishu.ReplyCard(ctx, a.ReplyTo, note, msgUUID(a.RunID, fmt.Sprintf("file%d-failed", i))); err != nil {
			return err
		}
	}
	return nil
}

// 占位卡片和新回复用不同的 uuid：占位卡片若超时但其实已发出，新回复不会被当成重复请求吞掉。
func (w *FeishuReplyWorker) card(ctx context.Context, a FeishuReplyArgs) error {
	card := feishu.ReplyCard(feishu.ReplyCardState{Text: a.Text, Error: a.Error})
	if a.CardID != "" {
		err := w.Feishu.PatchCard(ctx, a.CardID, card)
		if err == nil || !permanent(err) {
			return err
		}
		slog.Warn("patch reply card, replying a new one", "run", a.RunID, "err", err)
	}
	_, err := w.Feishu.ReplyCard(ctx, a.ReplyTo, card, msgUUID(a.RunID, "reply"))
	return err
}
