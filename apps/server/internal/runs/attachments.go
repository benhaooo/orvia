package runs

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"

	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/sandbox"
	"orvia/internal/timeline"
)

// attachment 是 user_messages.attachments 里完整的一项。
type attachment struct {
	chat.Attachment
	// 文件在飞书里的位置。网页上传的附件没有。
	Feishu *feishu.Resource `json:"feishu,omitempty"`
}

// listJSON 把列表写成 JSON，空列表返回 nil，由数据库填默认值。
func listJSON[T any](list []T) json.RawMessage {
	if len(list) == 0 {
		return nil
	}
	raw, _ := json.Marshal(list)
	return raw
}

// wording 是消息在飞书里和给模型看的写法：只发了附件时，写明发来了什么。
func wording(text string, files []chat.Attachment) string {
	return cmp.Or(text, "（发来了文件："+chat.Names(files)+"）")
}

// say 把一条员工消息写成给模型看的话，并把附件放进电脑。
func (w *Worker) say(ctx context.Context, m query.UserMessage, box *sandbox.Run) string {
	var list []attachment
	var ui []chat.UIState
	_ = json.Unmarshal(m.Attachments, &list)
	_ = json.Unmarshal(m.Ui, &ui)
	note := ""
	switch {
	case len(list) == 0:
	case !box.Active():
		note = "\n\n（员工发来了文件，但这个智能体没有开启「电脑」，打不开文件。请告诉员工。）"
	default:
		note = "\n\n附件：" + w.useAttachments(ctx, m, list, box)
	}
	files := make([]chat.Attachment, len(list))
	for i, a := range list {
		files[i] = a.Attachment
	}
	return wording(m.Text, files) + uiNote(ui) + note
}

// useAttachments 把附件放进电脑，返回给模型看的清单。飞书的附件这时才下载，下载后网页上的这条消息就能打开它们。
func (w *Worker) useAttachments(ctx context.Context, m query.UserMessage, list []attachment, box *sandbox.Run) string {
	var b strings.Builder
	downloaded := false
	for i := range list {
		a := &list[i]
		path, err := "", error(nil)
		if a.FileID == "" {
			err = w.download(ctx, a, box)
			downloaded = downloaded || err == nil
		}
		if err == nil {
			path, err = box.UseInput(ctx, a.FileID)
		}
		if err != nil {
			slog.Warn("attachment", "message", m.ID, "err", err)
			b.WriteString("\n- （附件「" + a.Name + "」没能取到：" + err.Error() + "）")
			continue
		}
		b.WriteString("\n- " + path)
	}
	if downloaded {
		if err := w.saveAttachments(ctx, m, list); err != nil {
			slog.Warn("save attachments", "message", m.ID, "err", err)
		}
	}
	return b.String()
}

func (w *Worker) download(ctx context.Context, a *attachment, box *sandbox.Run) error {
	name, data, err := w.Feishu.Download(ctx, feishu.Attachment{Name: a.Name, Resource: *a.Feishu})
	if err != nil {
		return err
	}
	f, err := box.SaveInput(ctx, name, data)
	if err != nil {
		return err
	}
	a.FileID, a.Name, a.Size = f.ID, f.Name, f.Size
	return nil
}

func (w *Worker) saveAttachments(ctx context.Context, m query.UserMessage, list []attachment) error {
	m.Attachments = listJSON(list)
	return db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		if err := query.New(tx).SetAttachments(ctx, query.SetAttachmentsParams{ID: m.ID, Attachments: m.Attachments}); err != nil {
			return err
		}
		return timeline.EmitUser(ctx, tx, m, false)
	})
}
