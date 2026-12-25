package runs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/chat"
	"orvia/internal/confirmations"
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
	ag := scalar(t, pool, `insert into agents(name,system_prompt,persona) values ('a','p','{}') returning id`)
	execSQL(t, pool, `insert into agent_tools(agent_id,tool) values ($1,'current_time')`, ag)
	user := scalar(t, pool, `insert into users(name) values ('甲') returning id`)
	conv := scalar(t, pool, `insert into conversations(agent_id,kind,user_id) values ($1,'web',$2) returning id`, ag, user)
	box := crypto.New("test")
	fs := feishu.NewService(pool, box)
	jobs, err := queue.New(pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	hub := notify.New(pool)
	w := &Worker{Pool: pool, Notify: hub, Confirmations: confirmations.New(pool, hub), Models: models.New(pool, nil), Connectors: connectors.New(pool, box, ""), Sandbox: &sandbox.Service{}, Feishu: fs, Tasks: tasks.New(pool), Jobs: jobs.Client}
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
	return NewEnqueuer(pool, jobs, notify.New(pool), feishu.NewService(pool, crypto.New("test")), nil, "https://orvia.test")
}

func TestBotIgnoresMessagesItMustNotAnswer(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	execSQL(t, pool, `insert into deployment (name) values ('默认企业')`)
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
	execSQL(t, pool, `insert into deployment (name) values ('默认企业')`)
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
	execSQL(t, pool, `insert into deployment (name) values ('默认企业')`)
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEnqueueFeishuJoining(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	box := crypto.New("test")
	execSQL(t, pool, `insert into deployment (name) values ('默认企业')`)
	agent := scalar(t, pool, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	execSQL(t, pool, `insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_test', $1, 'feishu', $2)`, box.Encrypt("secret"), agent)

	type replyCall struct {
		path    string
		content string
		uuid    string
	}
	var mu sync.Mutex
	var replies []replyCall
	original := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var resp any
		switch {
		case strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal"):
			resp = map[string]any{"code": 0, "tenant_access_token": "tok", "expire": 7200}
		case strings.HasSuffix(r.URL.Path, "/reply"):
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			replies = append(replies, replyCall{path: r.URL.Path, content: body["content"], uuid: body["uuid"]})
			mu.Unlock()
			resp = map[string]any{"code": 0, "data": map[string]string{"message_id": "om_reply"}}
		default:
			resp = map[string]any{"code": 0, "data": map[string]any{"user": map[string]string{"name": "新同事"}}}
		}
		raw, _ := json.Marshal(resp)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	fs := feishu.NewService(pool, box)
	if err := fs.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err := queue.New(pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := NewEnqueuer(pool, jobs, notify.New(pool), fs, nil, "https://orvia.test")
	counts := func() string {
		return scalar(t, pool, `select (select count(*) from users) || ' ' || (select count(*) from conversations) || ' ' || (select count(*) from user_messages)`)
	}
	popReply := func() replyCall {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if len(replies) == 0 {
			t.Fatal("expected a reply card")
		}
		c := replies[len(replies)-1]
		replies = nil
		return c
	}

	// 1. auto_join 关闭：不建成员、不存消息，回复「先关联你的账号」卡片并用消息 ID 去重。
	execSQL(t, pool, `update deployment set auto_join = false, allowed_domains = '{}'`)
	stranger := feishu.Inbound{AppID: "cli_test", ChatID: "oc_1", ChatType: "p2p", MessageID: "om_deny_1", OpenID: "ou_s1", UnionID: "on_s1", Text: "你好"}
	if err := e.EnqueueFeishu(ctx, stranger); err != nil {
		t.Fatal(err)
	}
	if counts() != "0 0 0" {
		t.Fatalf("auto_join off created records: %s", counts())
	}
	r := popReply()
	if r.uuid != "om_deny_1" {
		t.Fatalf("uuid=%q", r.uuid)
	}
	for _, want := range []string{"先关联你的账号", "去关联", "https://orvia.test/me"} {
		if !strings.Contains(r.content, want) {
			t.Fatalf("reply card missing %q: %s", want, r.content)
		}
	}

	// 超长消息 ID 重复投递：去重键不超过 50 字符且两次一致。
	longMsg := stranger
	longMsg.MessageID = "om_" + strings.Repeat("9", 60)
	if err := e.EnqueueFeishu(ctx, longMsg); err != nil {
		t.Fatal(err)
	}
	firstUUID := popReply().uuid
	if err := e.EnqueueFeishu(ctx, longMsg); err != nil {
		t.Fatal(err)
	}
	secondUUID := popReply().uuid
	if firstUUID == "" || len(firstUUID) > 50 || firstUUID != secondUUID {
		t.Fatalf("long message uuids: %q vs %q", firstUUID, secondUUID)
	}

	// 2. 设了域名限制：飞书不能自动建成员，同样回复「先关联你的账号」卡片。
	execSQL(t, pool, `update deployment set auto_join = true, allowed_domains = '{example.com}'`)
	stranger.MessageID = "om_deny_2"
	if err := e.EnqueueFeishu(ctx, stranger); err != nil {
		t.Fatal(err)
	}
	if counts() != "0 0 0" {
		t.Fatalf("allowed_domains created records: %s", counts())
	}
	if r := popReply(); r.uuid != "om_deny_2" || !strings.Contains(r.content, "先关联你的账号") {
		t.Fatalf("allowed_domains reply: %+v", r)
	}

	// 3. 已有成员不受 auto_join 关闭和 allowed_domains 限制影响。
	execSQL(t, pool, `update deployment set auto_join = false, allowed_domains = '{example.com}'`)
	existing := scalar(t, pool, `insert into users (name) values ('老成员') returning id`)
	execSQL(t, pool, `insert into feishu_accounts values ($1, 'cli_test', 'ou_old', 'on_old')`, existing)
	if err := e.EnqueueFeishu(ctx, feishu.Inbound{AppID: "cli_test", ChatID: "oc_old", ChatType: "p2p", MessageID: "om_old", OpenID: "ou_old", UnionID: "on_old", Text: "在吗"}); err != nil {
		t.Fatal(err)
	}
	if counts() != "1 1 1" {
		t.Fatalf("existing member counts: %s", counts())
	}
	mu.Lock()
	gotReplies := len(replies)
	mu.Unlock()
	if gotReplies != 0 {
		t.Fatalf("existing member got %d unexpected replies", gotReplies)
	}

	// 4. 停用成员回复停用说明，不存消息。
	execSQL(t, pool, `update users set status = 'disabled' where id = $1`, existing)
	if err := e.EnqueueFeishu(ctx, feishu.Inbound{AppID: "cli_test", ChatID: "oc_old", ChatType: "p2p", MessageID: "om_dis", OpenID: "ou_old", UnionID: "on_old", Text: "还能用吗"}); err != nil {
		t.Fatal(err)
	}
	if counts() != "1 1 1" {
		t.Fatalf("disabled member counts: %s", counts())
	}
	if r := popReply(); r.uuid != "om_dis" || !strings.Contains(r.content, "已停用") || strings.Contains(r.content, "先关联你的账号") {
		t.Fatalf("disabled member reply: %+v", r)
	}

	// 5. 允许自动加入且无域名限制时，陌生人正常建成员并入队。
	execSQL(t, pool, `update deployment set auto_join = true, allowed_domains = '{}'`)
	stranger.MessageID = "om_ok"
	if err := e.EnqueueFeishu(ctx, stranger); err != nil {
		t.Fatal(err)
	}
	if counts() != "2 2 2" {
		t.Fatalf("open auto_join counts: %s", counts())
	}
}
