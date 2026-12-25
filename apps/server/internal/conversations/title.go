package conversations

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"orvia/internal/chat"
	"orvia/internal/models"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
	"orvia/internal/timeline"
)

const (
	titleTimeout = 30 * time.Second
	titleMaxLen  = 20
	// 只给模型看消息开头，够判断要做什么即可。
	titleInputLen = 1000
)

const titleSystem = "你为对话起标题。读员工发来的第一条消息，用不超过 12 个字概括员工要做的事，直接输出标题本身。"

// TitleWorker 用默认模型为新的网页对话起短标题；失败时保留发消息时写入的截取标题。
type TitleWorker struct {
	river.WorkerDefaults[queue.TitleArgs]
	Pool     *db.Pool
	Complete func(ctx context.Context, system, prompt string) (string, error)
}

func (w *TitleWorker) Timeout(*river.Job[queue.TitleArgs]) time.Duration {
	return titleTimeout + 15*time.Second
}

func (w *TitleWorker) Work(ctx context.Context, job *river.Job[queue.TitleArgs]) error {
	q := query.New(w.Pool)
	first, err := q.FirstUserMessage(ctx, job.Args.ConversationID)
	if db.NoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var files []chat.Attachment
	if err := json.Unmarshal(first.Attachments, &files); err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, titleTimeout)
	out, err := w.Complete(callCtx, titleSystem, "员工的第一条消息：\n\n"+clipTitleInput(cmp.Or(first.Text, chat.Names(files)))+"\n\n只输出标题。")
	cancel()
	if _, ok := models.IsUnavailable(err); ok {
		return river.JobCancel(err)
	}
	if err != nil {
		return err
	}
	title := cleanTitle(out)
	if title == "" || title == job.Args.Draft {
		return nil
	}
	return db.Tx(ctx, w.Pool, func(tx pgx.Tx) error {
		n, err := query.New(tx).ReplaceDraftTitle(ctx, query.ReplaceDraftTitleParams{
			ID: job.Args.ConversationID, Draft: &job.Args.Draft, Title: &title,
		})
		if err != nil || n == 0 {
			return err
		}
		return timeline.Emit(ctx, tx, job.Args.ConversationID, nil, timeline.Title{Title: title})
	})
}

func clipTitleInput(s string) string {
	r := []rune(s)
	return string(r[:min(len(r), titleInputLen)])
}

// cleanTitle 取模型输出的第一行，去掉"标题："前缀、包裹的引号书名号和句末标点，最长 titleMaxLen 个字。
func cleanTitle(out string) string {
	s := strings.TrimSpace(out)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	for _, p := range []string{"标题：", "标题:"} {
		s = strings.TrimPrefix(s, p)
	}
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("\"'“”‘’「」『』《》【】*`#。.，,！!？?：:；;", r)
	})
	r := []rune(s)
	return string(r[:min(len(r), titleMaxLen)])
}
