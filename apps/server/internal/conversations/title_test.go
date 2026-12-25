package conversations

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/chat"
	"orvia/internal/models"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/runs"
)

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"检查运行环境":                 "检查运行环境",
		"「检查运行环境」。":              "检查运行环境",
		"标题：整理 2026 就业数据\n下面是说明": "整理 2026 就业数据",
		"  **周报   汇总**  ":        "周报 汇总",
		"“":                      "",
		"一二三四五六七八九十一二三四五六七八九十一二三四五": "一二三四五六七八九十一二三四五六七八九十",
	} {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

const draft = "帮我在你的电脑里查一下环境：系统版本、磁盘空间"

func titleJob(conv string) *river.Job[queue.TitleArgs] {
	return &river.Job[queue.TitleArgs]{Args: queue.TitleArgs{ConversationID: conv, Draft: draft}}
}

func answer(s string, err error) func(context.Context, string, string) (string, error) {
	return func(context.Context, string, string) (string, error) { return s, err }
}

func TestFirstWebMessageQueuesTitleJob(t *testing.T) {
	f := fixture(t)
	ctx := t.Context()
	jobs, err := queue.New(f.pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := runs.NewEnqueuer(f.pool, jobs, notify.New(f.pool), nil, access.New(f.pool, nil), "")
	f.exec("update conversations set kind='web' where id=$1", f.conv)
	me := auth.User{ID: f.user, Name: "小王"}
	for _, text := range []string{"帮我查一下\n环境", "再问一句"} {
		if _, err := e.EnqueueWeb(ctx, &me, f.conv, runs.WebMessage{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	var queued string
	if err := f.pool.QueryRow(ctx, `select count(*), max(args->>'draft') from river_job where kind='conversation_title' and args->>'conversationId'=$1`, f.conv).Scan(&n, &queued); err != nil {
		t.Fatal(err)
	}
	if n != 1 || queued != "帮我查一下 环境" {
		t.Fatal(n, queued)
	}
}

func TestTitleWorkerReplacesOnlyTheDraft(t *testing.T) {
	f := fixture(t)
	ctx := t.Context()
	q := query.New(f.pool)
	f.exec("update conversations set kind='web', title=$2 where id=$1", f.conv, draft)
	f.run("帮我在你的电脑里查一下环境：系统版本、磁盘空间、Python 版本", chat.RunSucceeded)
	f.run("第二句", chat.RunSucceeded)
	title := func() string {
		var s string
		if err := f.pool.QueryRow(ctx, "select title from conversations where id=$1", f.conv).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	titlePushes := func() []query.PushesAfterRow {
		all, err := q.PushesAfter(ctx, query.PushesAfterParams{ConversationID: f.conv})
		if err != nil {
			t.Fatal(err)
		}
		return all
	}

	w := &TitleWorker{Pool: f.pool, Complete: answer("「检查运行环境」。", nil)}
	if err := w.Work(ctx, titleJob(f.conv)); err != nil {
		t.Fatal(err)
	}
	if got := title(); got != "检查运行环境" {
		t.Fatal(got)
	}
	if got := titlePushes(); len(got) != 1 || got[0].Type != "title" || string(got[0].Data) != `{"title": "检查运行环境"}` {
		t.Fatal(got)
	}

	f.exec("update conversations set title='我自己起的名字' where id=$1", f.conv)
	w.Complete = answer("另一个标题", nil)
	if err := w.Work(ctx, titleJob(f.conv)); err != nil {
		t.Fatal(err)
	}
	if got := title(); got != "我自己起的名字" || len(titlePushes()) != 1 {
		t.Fatal(got, titlePushes())
	}

	// 第一条消息只有附件时，按附件名起标题。
	f.exec("update conversations set title=$2 where id=$1", f.conv, draft)
	f.exec(`update user_messages set text='', attachments='[{"name":"预算.xlsx"},{"name":"说明.pdf"}]' where text<>'第二句'`)
	asked := ""
	w.Complete = func(_ context.Context, _, prompt string) (string, error) { asked = prompt; return "", nil }
	if err := w.Work(ctx, titleJob(f.conv)); err != nil || !strings.Contains(asked, "预算.xlsx、说明.pdf") {
		t.Fatal(asked, err)
	}

	w.Complete = answer("", &models.UnavailableError{Msg: "没有默认模型"})
	var cancel *rivertype.JobCancelError
	if err := w.Work(ctx, titleJob(f.conv)); !errors.As(err, &cancel) {
		t.Fatal(err)
	}
	w.Complete = answer("", errors.New("timeout"))
	if err := w.Work(ctx, titleJob(f.conv)); err == nil {
		t.Fatal("transient model errors should be retried")
	}
	w.Complete = answer("「」", nil)
	if err := w.Work(ctx, titleJob(f.conv)); err != nil {
		t.Fatal(err)
	}
	if got := title(); got != draft || len(titlePushes()) != 1 {
		t.Fatal(got)
	}
}
