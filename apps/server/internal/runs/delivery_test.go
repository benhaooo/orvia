package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/agent"
	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/files"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/tasks"
)

// fakeFeishu 按飞书文档模拟 uuid 去重：相同 uuid 至多成功发送一次。文档没写重复请求返回什么，这里取最不利的情况：成功但没有 message_id。
type fakeFeishu struct {
	mu       sync.Mutex
	app      string
	fail     func(op, key string) error
	requests []string
	sent     []string
	uuids    map[string]bool
	patches  map[string]string
	next     int
}

func newFakeFeishu() *fakeFeishu {
	return &fakeFeishu{app: "cli_test", uuids: map[string]bool{}, patches: map[string]string{}}
}

func (f *fakeFeishu) AppID() string { return f.app }

func (f *fakeFeishu) message(op, uuid, content string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, op+" "+uuid)
	if f.fail != nil {
		if err := f.fail(op, uuid); err != nil {
			return "", err
		}
	}
	if uuid != "" && f.uuids[uuid] {
		return "", nil
	}
	f.uuids[uuid] = true
	f.sent = append(f.sent, op+" "+uuid+"\x00"+content)
	f.next++
	return fmt.Sprintf("om_%d", f.next), nil
}

func (f *fakeFeishu) ReplyCard(_ context.Context, _, card, uuid string) (string, error) {
	return f.message("reply", uuid, card)
}

func (f *fakeFeishu) PatchCard(_ context.Context, messageID, card string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, "patch "+messageID)
	if f.fail != nil {
		if err := f.fail("patch", messageID); err != nil {
			return err
		}
	}
	f.patches[messageID] = card
	f.sent = append(f.sent, "patch "+messageID+"\x00"+card)
	return nil
}

func (f *fakeFeishu) ReplyFile(_ context.Context, _, name string, _ []byte, uuid string) error {
	_, err := f.message("reply_file", uuid, name)
	return err
}

func (f *fakeFeishu) Send(_ context.Context, _, toID, _, content, uuid string) (string, error) {
	return f.message("send "+toID, uuid, content)
}

func (f *fakeFeishu) SendFile(_ context.Context, _, toID, name string, _ []byte, uuid string) error {
	_, err := f.message("send_file "+toID, uuid, name)
	return err
}

// delivered 列出真正送达的消息（不含被去重的重复请求），用 | 连接。
func (f *fakeFeishu) delivered() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.sent))
	for i, s := range f.sent {
		out[i], _, _ = strings.Cut(s, "\x00")
	}
	return strings.Join(out, "|")
}

func (f *fakeFeishu) content(op string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.sent {
		if head, body, _ := strings.Cut(s, "\x00"); head == op {
			return body
		}
	}
	return ""
}

// failOnce 让 op、key 对应的第一次请求失败。
func failOnce(op, key string, err error) func(string, string) error {
	var once sync.Once
	return func(o, k string) error {
		var out error
		if o == op && k == key {
			once.Do(func() { out = err })
		}
		return out
	}
}

func countJobs(t *testing.T, pool *db.Pool, kind string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `select count(*) from river_job where kind = $1`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func jobArgs[T any](t *testing.T, pool *db.Pool, kind string) T {
	t.Helper()
	var raw []byte
	var args T
	if err := pool.QueryRow(t.Context(), `select args from river_job where kind = $1`, kind).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	return args
}

func deliveryJob[T river.JobArgs](args T, attempt int) *river.Job[T] {
	return &river.Job[T]{Args: args, JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: deliveryOpts.MaxAttempts, CreatedAt: time.Now()}}
}

func cancelled(err error) bool {
	_, ok := errors.AsType[*river.JobCancelError](err)
	return ok
}

func addFile(t *testing.T, w *Worker, r *run, name string) DeliveryFile {
	t.Helper()
	id := scalar(t, w.Pool, `insert into files (conversation_id,run_id,source,path,version,name,mime_type,size,sha256,content)
 values($1,$2,'output','outputs/'||$3,1,$3,'text/plain',1,'digest','1') returning id`, r.ConversationID, r.ID, name)
	return DeliveryFile{ID: id, Name: name}
}

func TestFeishuReplyRetryDoesNotResend(t *testing.T) {
	w, r := started(t)
	f := newFakeFeishu()
	worker := &FeishuReplyWorker{Feishu: f, Queries: query.New(w.Pool)}
	a := FeishuReplyArgs{
		RunID: r.ID, AppID: "cli_test", ReplyTo: "om_ask", Text: "完成",
		Files: []DeliveryFile{addFile(t, w, r, "a.txt"), addFile(t, w, r, "b.txt")},
	}
	// 第二个文件超时：卡片和第一个文件其实已经送达。
	f.fail = failOnce("reply_file", r.ID+":file1", errors.New("i/o timeout"))
	err := worker.Work(t.Context(), deliveryJob(a, 1))
	if err == nil || cancelled(err) {
		t.Fatalf("a timeout should be retried: %v", err)
	}
	if err := worker.Work(t.Context(), deliveryJob(a, 2)); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("reply %[1]s:reply|reply_file %[1]s:file0|reply_file %[1]s:file1", r.ID)
	if got := f.delivered(); got != want {
		t.Fatalf("delivered=%s", got)
	}
	if n := len(f.requests); n != 6 {
		t.Fatalf("the retry should resend every step under the same uuid: %v", f.requests)
	}
}

func TestFeishuReplyPermanentFailures(t *testing.T) {
	recalled := &feishu.Error{Code: 230011, Msg: "The message is recalled."}
	for _, tc := range []struct {
		name, cardID string
		fail         func(op, key string) error
		missingFile  bool
		cancel       bool
		want         string
	}{
		{name: "placeholder recalled", cardID: "om_card", fail: func(op, _ string) error {
			if op == "patch" {
				return recalled
			}
			return nil
		}, want: "reply %[1]s:reply|reply_file %[1]s:file0"},
		{name: "file rejected", fail: func(op, _ string) error {
			if op == "reply_file" {
				return &feishu.Error{Code: 230035, Msg: "Send Message Permission deny."}
			}
			return nil
		}, want: "reply %[1]s:reply|reply %[1]s:file0-failed"},
		{name: "file upload not permitted", fail: func(op, _ string) error {
			if op == "reply_file" {
				return &feishu.Error{Code: feishu.CodeAppScopeMissing, Msg: "Access denied. One of the following scopes is required: [im:resource:upload, im:resource]."}
			}
			return nil
		}, want: "reply %[1]s:reply|reply %[1]s:file0-failed"},
		{name: "file gone", missingFile: true, want: "reply %[1]s:reply|reply %[1]s:file0-failed"},
		{name: "question recalled", fail: func(op, _ string) error {
			if op == "reply" {
				return recalled
			}
			return nil
		}, cancel: true},
		{name: "feishu disconnected", fail: func(string, string) error { return fmt.Errorf("app: %w", feishu.ErrNotConfigured) }, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, r := started(t)
			f := newFakeFeishu()
			f.fail = tc.fail
			file := addFile(t, w, r, "a.txt")
			if tc.missingFile {
				file.ID = scalar(t, w.Pool, `select gen_random_uuid()::text`)
			}
			a := FeishuReplyArgs{RunID: r.ID, AppID: "cli_test", ReplyTo: "om_ask", CardID: tc.cardID, Text: "完成", Files: []DeliveryFile{file}}
			err := (&FeishuReplyWorker{Feishu: f, Queries: query.New(w.Pool)}).Work(t.Context(), deliveryJob(a, 1))
			if cancelled(err) != tc.cancel || (!tc.cancel && err != nil) {
				t.Fatalf("err=%v", err)
			}
			want := ""
			if tc.want != "" {
				want = fmt.Sprintf(tc.want, r.ID)
			}
			if got := f.delivered(); got != want {
				t.Fatalf("delivered=%s want %s", got, want)
			}
			if got := deliveryError(t, w, r.ID); (got == "回复没能发到飞书") != tc.cancel {
				t.Fatalf("delivery error %q", got)
			}
		})
	}
}

func TestDeliveryRetryLimits(t *testing.T) {
	w, r := started(t)
	a := FeishuReplyArgs{RunID: r.ID, AppID: "cli_test", ReplyTo: "om_ask", Text: "完成"}
	worker := func(f *fakeFeishu) *FeishuReplyWorker {
		return &FeishuReplyWorker{Feishu: f, Queries: query.New(w.Pool)}
	}

	// 第一次尝试之前什么都没发过，入队再久也照常发；超过去重窗口后重发可能重复，停止重试。
	f := newFakeFeishu()
	late := deliveryJob(a, 1)
	late.CreatedAt = time.Now().Add(-deliveryWindow - time.Minute)
	if err := worker(f).Work(t.Context(), late); err != nil || f.delivered() != "reply "+r.ID+":reply" {
		t.Fatalf("err=%v delivered=%s", err, f.delivered())
	}

	f = newFakeFeishu()
	f.fail = func(string, string) error { return &feishu.Error{Code: 230020, Msg: "frequency limit"} }
	if err := worker(f).Work(t.Context(), deliveryJob(a, 3)); err == nil || cancelled(err) {
		t.Fatalf("rate limit should be retried: %v", err)
	}
	if got := deliveryError(t, w, r.ID); got != "" {
		t.Fatalf("recorded %q before giving up", got)
	}
	if err := worker(f).Work(t.Context(), deliveryJob(a, deliveryOpts.MaxAttempts)); !cancelled(err) {
		t.Fatalf("last attempt should give up: %v", err)
	}
	f = newFakeFeishu()
	late.Attempt = 2
	if err := worker(f).Work(t.Context(), late); !cancelled(err) || len(f.requests) != 0 {
		t.Fatalf("err=%v requests=%v", err, f.requests)
	}
	if last := deliveryRetry(deliveryOpts.MaxAttempts); time.Until(last) > 5*time.Minute+time.Second {
		t.Fatalf("retry backoff is not capped: %v", time.Until(last))
	}
}

func deliveryError(t *testing.T, w *Worker, runID string) string {
	t.Helper()
	return scalar(t, w.Pool, `select coalesce(delivery_error, '') from runs where id = $1`, runID)
}

// 应用换掉后，要回复的消息和要修改的卡片都用不了了：不请求飞书，也不重试。
func TestReplyStopsWhenTheAppIsReplaced(t *testing.T) {
	w, r := started(t)
	f := newFakeFeishu()
	f.app = "cli_new"
	reply := FeishuReplyArgs{RunID: r.ID, AppID: "cli_test", ReplyTo: "om_ask", CardID: "om_card", Text: "完成"}
	err := (&FeishuReplyWorker{Feishu: f, Queries: query.New(w.Pool)}).Work(t.Context(), deliveryJob(reply, 1))
	if !cancelled(err) || len(f.requests) != 0 || deliveryError(t, w, r.ID) == "" {
		t.Fatalf("err=%v requests=%v", err, f.requests)
	}
}

// ofTask 把 run 变成一个定时任务的 run，创建人就是发起人，已关联飞书。返回创建人的 open_id。
func ofTask(t *testing.T, w *Worker, r *run, to tasks.DeliverTo) (openID string) {
	t.Helper()
	openID = "ou_" + r.UserID
	execSQL(t, w.Pool, `insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_test', 's', 'feishu', $1)`, r.AgentID)
	execSQL(t, w.Pool, `insert into feishu_accounts (user_id, app_id, open_id, union_id) values ($1, 'cli_test', $2, 'on')`, r.UserID, openID)
	execSQL(t, w.Pool, `insert into scheduled_tasks (user_id, agent_id, name, prompt, cron, deliver_to, chat_id, chat_name, conversation_id, next_run_at)
 values ($1, $2, '周报', '写周报', '0 9 * * 1', $3, case $3 when 'feishu_group' then 'oc_chat' end, case $3 when 'feishu_group' then '周报群' end, $4, now())`,
		r.UserID, r.AgentID, string(to), r.ConversationID)
	execSQL(t, w.Pool, `update conversations set kind = 'scheduled' where id = $1`, r.ConversationID)
	r.conv.Kind = string(chat.KindScheduled)
	if err := w.prepare(t.Context(), r); err != nil || r.task == nil || r.card != nil {
		t.Fatalf("task=%v card=%v err=%v", r.task, r.card, err)
	}
	return openID
}

// lastOutcome 返回任务列表里显示的最近一次运行。
func lastOutcome(t *testing.T, w *Worker, r *run) (status chat.RunStatus, undelivered string) {
	t.Helper()
	list, err := w.Tasks.List(t.Context(), r.UserID)
	if err != nil || len(list) != 1 || list[0].LastRun == nil {
		t.Fatalf("tasks %v, %v", list, err)
	}
	if e := list[0].LastRun.DeliveryError; e != nil {
		undelivered = *e
	}
	return list[0].LastRun.Status, undelivered
}

func TestTaskResultDelivery(t *testing.T) {
	const unlinked = `delete from feishu_accounts`
	reject := func(prefix string) func(op, key string) error {
		return func(op, _ string) error {
			if strings.HasPrefix(op, prefix) {
				return &feishu.Error{Code: 230002, Msg: "The bot can not be outside the group."}
			}
			return nil
		}
	}
	done := agent.RunResult{Text: "本周进展"}
	failed := agent.RunResult{Error: "model failed"}
	for _, tc := range []struct {
		name string
		to   tasks.DeliverTo
		res  agent.RunResult
		// 执行完、交付之前发生的事。
		before string
		fail   func(op, key string) error
		status chat.RunStatus
		// 任务列表里显示的没送达的原因。
		undelivered string
		// 送达的消息；%[1]s 是 run，%[2]s 是创建人。noJob 表示不投递交付任务。
		want  string
		noJob bool
		// 发给创建人的失败通知。
		notice  string
		retries int
	}{
		{name: "web", to: tasks.DeliverWeb, res: done, status: chat.RunSucceeded, noJob: true},
		{name: "web, run failed", to: tasks.DeliverWeb, res: failed, status: chat.RunFailed, noJob: true},
		{name: "web, no result", to: tasks.DeliverWeb, status: chat.RunFailed, noJob: true},
		{name: "group", to: tasks.DeliverGroup, res: done, status: chat.RunSucceeded, want: "send oc_chat %[1]s:result|send_file oc_chat %[1]s:file0"},
		{name: "dm", to: tasks.DeliverDM, res: done, status: chat.RunSucceeded, want: "send %[2]s %[1]s:result|send_file %[2]s %[1]s:file0"},
		{
			name: "group unreachable", to: tasks.DeliverGroup, res: done, fail: reject("send oc_chat"), status: chat.RunSucceeded,
			undelivered: "结果没能发到飞书群「周报群」", want: "send %[2]s %[1]s:notify", notice: "结果没能发到飞书群「周报群」",
		},
		{
			name: "group rejects the file", to: tasks.DeliverGroup, res: done, fail: reject("send_file"), status: chat.RunSucceeded,
			undelivered: "文件「周报.docx」没能发到飞书群「周报群」", want: "send oc_chat %[1]s:result|send %[2]s %[1]s:notify", notice: "文件「周报.docx」没能发到",
		},
		{name: "group unreachable, owner not linked", to: tasks.DeliverGroup, res: done, before: unlinked, fail: reject("send oc_chat"), status: chat.RunSucceeded, undelivered: "结果没能发到飞书群「周报群」"},
		{name: "dm unreachable", to: tasks.DeliverDM, res: done, fail: reject("send"), status: chat.RunSucceeded, undelivered: "结果没能发到飞书私聊"},
		{name: "dm, owner not linked", to: tasks.DeliverDM, res: done, before: unlinked, status: chat.RunSucceeded, undelivered: "没有关联飞书，结果没能发出去。在个人页面关联后，下次会照常发送"},
		{name: "run failed", to: tasks.DeliverGroup, res: failed, status: chat.RunFailed, want: "send %[2]s %[1]s:notify", notice: DefaultUserError, retries: 1},
		{name: "run failed, owner not linked", to: tasks.DeliverGroup, res: failed, before: unlinked, status: chat.RunFailed},
		{name: "no result", to: tasks.DeliverDM, res: agent.RunResult{Text: "\n"}, status: chat.RunFailed, want: "send %[2]s %[1]s:notify", notice: "没有得到结果"},
		{name: "stopped", to: tasks.DeliverGroup, res: agent.RunResult{Aborted: true, Text: "写到一半"}, status: chat.RunAborted, noJob: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, r := started(t)
			openID := ofTask(t, w, r, tc.to)
			var delivered []files.File
			if tc.res.Text == done.Text {
				file := addFile(t, w, r, "周报.docx")
				delivered = []files.File{{ID: file.ID, Name: file.Name}}
			}
			if status, _ := lastOutcome(t, w, r); status != chat.RunRunning {
				t.Fatalf("shown as %s while running", status)
			}
			if err := w.finish(t.Context(), r, tc.res, delivered); err != nil {
				t.Fatal(err)
			}
			f := newFakeFeishu()
			if tc.noJob {
				if n := countJobs(t, w.Pool, "task_result"); n != 0 {
					t.Fatalf("%d delivery jobs", n)
				}
			} else {
				if tc.before != "" {
					execSQL(t, w.Pool, tc.before)
				}
				f.fail = tc.fail
				if tc.retries > 0 {
					f.fail = failOnce("send "+openID, r.ID+":notify", errors.New("i/o timeout"))
				}
				deliverResult(t, w, f, tc.retries, tc.undelivered != "")
			}
			want := ""
			if tc.want != "" {
				want = fmt.Sprintf(tc.want, r.ID, openID)
			}
			if got := f.delivered(); got != want {
				t.Fatalf("delivered=%s want %s", got, want)
			}
			if tc.notice != "" && !strings.Contains(f.content("send "+openID+" "+r.ID+":notify"), tc.notice) {
				t.Fatalf("notice does not say %q", tc.notice)
			}
			// 没送达不改变 run 的状态，任务列表另外显示原因。
			if status, undelivered := lastOutcome(t, w, r); status != tc.status || undelivered != tc.undelivered {
				t.Fatalf("shown as %s, undelivered %q", status, undelivered)
			}
		})
	}
}

// deliverResult 执行队列里的那个 task_result：先失败 retries 次再执行一次，gaveUp 是最后有没有放弃。
func deliverResult(t *testing.T, w *Worker, f *fakeFeishu, retries int, gaveUp bool) {
	t.Helper()
	args := jobArgs[TaskResultArgs](t, w.Pool, "task_result")
	worker := &TaskResultWorker{Feishu: f, Queries: query.New(w.Pool), Tasks: w.Tasks}
	for attempt := 1; attempt <= retries; attempt++ {
		if err := worker.Work(t.Context(), deliveryJob(args, attempt)); err == nil || cancelled(err) {
			t.Fatalf("attempt %d should be retried: %v", attempt, err)
		}
	}
	if err := worker.Work(t.Context(), deliveryJob(args, retries+1)); cancelled(err) != gaveUp || (!gaveUp && err != nil) {
		t.Fatalf("err=%v", err)
	}
}

// 换了飞书应用后，旧的 open_id 属于旧应用，不能再用：创建人重新关联之前算没送达，关联之后发到新的 open_id。失败通知也一样。
func TestTaskResultsFollowTheCurrentApp(t *testing.T) {
	outside := func(op, _ string) error {
		if op == "send oc_chat" {
			return &feishu.Error{Code: 230002, Msg: "The bot can not be outside the group."}
		}
		return nil
	}
	for _, tc := range []struct {
		name     string
		to       tasks.DeliverTo
		res      agent.RunResult
		relinked bool
		want     string
	}{
		{"dm, not linked again", tasks.DeliverDM, agent.RunResult{Text: "进展"}, false, ""},
		{"dm, linked again", tasks.DeliverDM, agent.RunResult{Text: "进展"}, true, "send ou_new %s:result"},
		{"group, not linked again", tasks.DeliverGroup, agent.RunResult{Text: "进展"}, false, ""},
		{"group, linked again", tasks.DeliverGroup, agent.RunResult{Text: "进展"}, true, "send ou_new %s:notify"},
		{"failed, not linked again", tasks.DeliverDM, agent.RunResult{Error: "x"}, false, ""},
		{"failed, linked again", tasks.DeliverDM, agent.RunResult{Error: "x"}, true, "send ou_new %s:notify"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, r := started(t)
			ofTask(t, w, r, tc.to)
			if err := w.finish(t.Context(), r, tc.res, nil); err != nil {
				t.Fatal(err)
			}
			execSQL(t, w.Pool, `update feishu_app set app_id = 'cli_new'`)
			if tc.relinked {
				execSQL(t, w.Pool, `update feishu_accounts set app_id = 'cli_new', open_id = 'ou_new'`)
			}
			f := newFakeFeishu()
			f.app, f.fail = "cli_new", outside
			// 新机器人不在群里，所以发到群里的总是送不到。
			undelivered := tc.res.Error == "" && (tc.to == tasks.DeliverGroup || !tc.relinked)
			deliverResult(t, w, f, 0, undelivered)
			want := ""
			if tc.want != "" {
				want = fmt.Sprintf(tc.want, r.ID)
			}
			if got := f.delivered(); got != want {
				t.Fatalf("delivered=%s want %s", got, want)
			}
			if _, why := lastOutcome(t, w, r); (why != "") != undelivered {
				t.Fatalf("undelivered %q", why)
			}
		})
	}
}

// 企业断开飞书后，不让创建人去关联一个不存在的应用。
func TestTaskResultWithoutFeishu(t *testing.T) {
	w, r := started(t)
	ofTask(t, w, r, tasks.DeliverDM)
	if err := w.finish(t.Context(), r, agent.RunResult{Text: "进展"}, nil); err != nil {
		t.Fatal(err)
	}
	execSQL(t, w.Pool, `delete from feishu_app`)
	f := newFakeFeishu()
	f.app = ""
	deliverResult(t, w, f, 0, true)
	if _, why := lastOutcome(t, w, r); why != "企业没有接入飞书，结果没能发出去" || len(f.requests) != 0 {
		t.Fatalf("undelivered %q, requests %v", why, f.requests)
	}
}

// 回归：定时任务的 run 被判定中断时，以前不通知创建人，任务列表里也看不到失败。
func TestInterruptedScheduledRunReportsToOwner(t *testing.T) {
	w, r := started(t)
	ofTask(t, w, r, tasks.DeliverGroup)
	if err := w.endLeftover(t.Context(), r.ConversationID); err != nil {
		t.Fatal(err)
	}
	if args := jobArgs[TaskResultArgs](t, w.Pool, "task_result"); args.Failure != errInterrupted.msg || args.ConversationID != r.ConversationID {
		t.Fatalf("args=%+v", args)
	}
	if status, _ := lastOutcome(t, w, r); status != chat.RunFailed {
		t.Fatalf("shown as %s", status)
	}
}

func TestPlaceholderRetriesWithTheSameUUID(t *testing.T) {
	f := newFakeFeishu()
	f.fail = failOnce("reply", "run1:card", errors.New("i/o timeout"))
	s := NewFeishuSink(f, "run1", "om_ask")
	s.Start(t.Context())
	s.Drain()
	s.Event(agent.Event{Type: "text", Text: "写到一半"}, nil)
	s.flush(t.Context())
	s.Event(agent.Event{Type: "text", Text: "写完了"}, nil)
	s.flush(t.Context())
	if got := f.delivered(); got != "reply run1:card|patch om_1" || s.cardID != "om_1" {
		t.Fatalf("delivered=%s card=%s", got, s.cardID)
	}
	if !strings.Contains(f.content("reply run1:card"), "写到一半") || !strings.Contains(f.patches["om_1"], "写完了") {
		t.Fatal("placeholder retry should carry the latest text")
	}

	// 一直发不出去时最多试 placeholderTries 次，不再每次刷新都请求。
	f = newFakeFeishu()
	f.fail = func(string, string) error { return errors.New("i/o timeout") }
	s = NewFeishuSink(f, "run2", "om_ask")
	s.Start(t.Context())
	s.Drain()
	for range placeholderTries + 2 {
		s.Event(agent.Event{Type: "text", Text: "x"}, nil)
		s.flush(t.Context())
	}
	if len(f.requests) != placeholderTries {
		t.Fatalf("requests=%v", f.requests)
	}
}
