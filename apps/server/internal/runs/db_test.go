package runs

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/chat"
	"orvia/internal/connectors"
	"orvia/internal/feishu"
	"orvia/internal/models"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/sandbox"
	"orvia/internal/tasks"
)

func scalar(t *testing.T, pool *db.Pool, sql string, args ...any) string {
	t.Helper()
	var v string
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func execSQL(t *testing.T, pool *db.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// queued 返回 worker，和网页会话里一条等待的消息。
func queued(t *testing.T) (*Worker, query.UserMessage) {
	t.Helper()
	pool := dbtest.Pool(t)
	ag := scalar(t, pool, `insert into agents(name,system_prompt,persona,tools) values ('a','p','{}','["current_time"]') returning id`)
	user := scalar(t, pool, `insert into users(name) values ('甲') returning id`)
	conv := scalar(t, pool, `insert into conversations(agent_id,kind,user_id) values ($1,'web',$2) returning id`, ag, user)
	box := crypto.New("test")
	fs := feishu.NewService(pool, box)
	jobs, err := queue.New(pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := &Worker{Pool: pool, Notify: notify.New(pool), Models: models.New(pool, nil), Connectors: connectors.New(pool, box, fs, ""), Sandbox: &sandbox.Service{}, Feishu: fs, Tasks: tasks.New(pool), Jobs: jobs.Client}
	w.Listen()
	return w, ask(t, w, conv, user, "你好")
}

// ask 在会话里存一条等待的消息。
func ask(t *testing.T, w *Worker, conv, user, text string) query.UserMessage {
	t.Helper()
	m, err := w.q.AddUserMessage(t.Context(), query.AddUserMessageParams{
		ConversationID: conv, UserID: user, UserName: "甲", Text: text, Via: string(chat.ViaWeb), Status: string(chat.MessagePending),
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// started 返回 worker，和刚开始处理一条消息的 run。
func started(t *testing.T) (*Worker, *run) {
	t.Helper()
	w, m := queued(t)
	return w, begin(t, w, m.ConversationID)
}

func begin(t *testing.T, w *Worker, conv string) *run {
	t.Helper()
	r, err := w.start(t.Context(), conv, uuid.New().String())
	if err != nil || r == nil {
		t.Fatalf("start: %v %v", r, err)
	}
	return r
}

func job(conv string) *river.Job[queue.MessagesArgs] {
	return &river.Job[queue.MessagesArgs]{Args: queue.MessagesArgs{ConversationID: conv}}
}

func work(t *testing.T, w *Worker, conv string) {
	t.Helper()
	if err := w.Work(t.Context(), job(conv)); err != nil {
		t.Fatal(err)
	}
}

func snoozed(err error) bool {
	_, ok := errors.AsType[*rivertype.JobSnoozeError](err)
	return ok
}

// lastRun 返回会话里最近一次 run 的 ID。
func lastRun(t *testing.T, w *Worker, conv string) string {
	t.Helper()
	return scalar(t, w.Pool, `select id from runs where conversation_id=$1 order by started_at desc limit 1`, conv)
}

// outcome 按发送的先后，列出会话里每条消息的状态，和处理它的 run 的状态。
func outcome(t *testing.T, w *Worker, conv string) string {
	t.Helper()
	return scalar(t, w.Pool, `select string_agg(m.text || ':' || m.status || coalesce(' ' || r.status, ''), ', ' order by m.created_at)
 from user_messages m left join runs r on r.id = m.run_id where m.conversation_id=$1`, conv)
}

func feishuEnqueuer(t *testing.T, pool *db.Pool) *Enqueuer {
	t.Helper()
	jobs, err := queue.New(pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// 没有加载应用配置，所以机器人回复说明时返回 ErrNotConfigured，测试不连飞书。
	return NewEnqueuer(pool, jobs, notify.New(pool), feishu.NewService(pool, crypto.New("test")), nil)
}

func TestBotIgnoresMessagesItMustNotAnswer(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	agent := scalar(t, pool, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	execSQL(t, pool, `insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_test', 's', 'feishu', $1)`, agent)
	user := scalar(t, pool, `insert into users (name, status) values ('甲', 'disabled') returning id`)
	execSQL(t, pool, `insert into feishu_accounts values ($1, 'cli_old', 'ou_old', 'on_1')`, user)
	e := feishuEnqueuer(t, pool)
	counts := func() string {
		return scalar(t, pool, `select (select count(*) from users) || ' ' || (select count(*) from conversations) || ' ' || (select count(*) from user_messages)`)
	}
	msg := feishu.Inbound{AppID: "cli_test", ChatID: "oc", ChatType: "p2p", MessageID: "om_1", OpenID: "ou_new", UnionID: "on_1", Text: "你好"}

	if err := e.EnqueueFeishu(ctx, msg); !errors.Is(err, feishu.ErrNotConfigured) || counts() != "1 0 0" {
		t.Fatalf("disabled member: %v, %s", err, counts())
	}
	replaced := msg
	replaced.AppID, replaced.UnionID = "cli_old", "on_stranger"
	if err := e.EnqueueFeishu(ctx, replaced); err != nil || counts() != "1 0 0" {
		t.Fatalf("message from a replaced app: %v, %s", err, counts())
	}
	execSQL(t, pool, `update users set status = 'active'`)
	execSQL(t, pool, `update feishu_app set enabled = false`)
	if err := e.EnqueueFeishu(ctx, msg); err != nil || counts() != "1 0 0" {
		t.Fatalf("message while switched off: %v, %s", err, counts())
	}
	execSQL(t, pool, `update feishu_app set enabled = true`)
	// 飞书会重复投递同一条消息。
	for range 2 {
		if err := e.EnqueueFeishu(ctx, msg); err != nil || counts() != "1 1 1" || countJobs(t, pool, "user_messages") != 1 {
			t.Fatalf("active member: %v, %s, %d jobs", err, counts(), countJobs(t, pool, "user_messages"))
		}
	}
	if got := scalar(t, pool, `select user_id || ' ' || feishu_message_id || ' ' || status from user_messages`); got != user+" om_1 pending" {
		t.Fatal(got)
	}
}

// 看不懂的飞书消息只存一条记录用来去重：只提示一次，不处理，也不算用量。
func TestUnsupportedFeishuMessages(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	agent := scalar(t, pool, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	execSQL(t, pool, `insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_test', 's', 'feishu', $1)`, agent)
	e := feishuEnqueuer(t, pool)
	sticker := feishu.Inbound{AppID: "cli_test", ChatID: "oc", ChatType: "p2p", MessageID: "om_1", OpenID: "ou_1", Unsupported: true}
	empty := sticker
	empty.MessageID, empty.Unsupported = "om_2", false
	for _, m := range []feishu.Inbound{sticker, empty} {
		if err := e.EnqueueFeishu(ctx, m); !errors.Is(err, feishu.ErrNotConfigured) {
			t.Fatalf("the member was not told: %v", err)
		}
		if err := e.EnqueueFeishu(ctx, m); err != nil {
			t.Fatalf("told twice: %v", err)
		}
	}
	if got := scalar(t, pool, `select count(*) || ' ' || min(status) || ' ' || max(status) from user_messages`); got != "2 unsupported unsupported" || countJobs(t, pool, "user_messages") != 0 {
		t.Fatal(got)
	}
	q := query.New(pool)
	st, err := q.FeishuStats(ctx)
	if err != nil || st.Runs7d != 0 || st.People7d != 0 {
		t.Fatalf("Feishu stats: %+v %v", st, err)
	}
	overview, err := q.OverviewTotals(ctx, 7)
	if err != nil || overview.Runs != 0 || overview.Users != 0 {
		t.Fatalf("overview: %+v %v", overview, err)
	}
	atlas, err := q.AtlasTotals(ctx, 7)
	if err != nil || atlas.Runs != 0 {
		t.Fatalf("atlas: %+v %v", atlas, err)
	}
}

func TestFeishuAttachmentsKeepWhereToDownload(t *testing.T) {
	pool := dbtest.Pool(t)
	agent := scalar(t, pool, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	execSQL(t, pool, `insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_test', 's', 'feishu', $1)`, agent)
	file := feishu.Attachment{Name: "报告.pdf", Kind: "file", Key: "k", MessageID: "om_quoted"}
	msg := feishu.Inbound{AppID: "cli_test", ChatID: "oc", ChatType: "p2p", MessageID: "om_1", OpenID: "ou_1", Attachments: []feishu.Attachment{file}}
	if err := feishuEnqueuer(t, pool).EnqueueFeishu(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	want := `[{"name": "报告.pdf", "feishu": {"key": "k", "kind": "file", "messageId": "om_quoted"}}]`
	if got := scalar(t, pool, `select attachments::text from user_messages where text = '' and status = 'pending'`); got != want {
		t.Fatal(got)
	}
}
