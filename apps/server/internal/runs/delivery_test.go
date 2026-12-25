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

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"orvia/internal/agent"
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
	w, r := queuedRun(t)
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
			w, r := queuedRun(t)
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
		})
	}
}

func TestDeliveryRetryLimits(t *testing.T) {
	w, r := queuedRun(t)
	a := FeishuReplyArgs{RunID: r.ID, AppID: "cli_test", ReplyTo: "om_ask", Text: "完成"}
	worker := func(f *fakeFeishu) *FeishuReplyWorker {
		return &FeishuReplyWorker{Feishu: f, Queries: query.New(w.Pool)}
	}

	// 超过去重窗口后重发可能重复，停止重试；第一次尝试之前什么都没发过，入队再久也照常发。
	f := newFakeFeishu()
	late := deliveryJob(a, 2)
	late.CreatedAt = time.Now().Add(-deliveryWindow - time.Minute)
	if err := worker(f).Work(t.Context(), late); !cancelled(err) || len(f.requests) != 0 {
		t.Fatalf("err=%v requests=%v", err, f.requests)
	}
	late.Attempt = 1
	if err := worker(f).Work(t.Context(), late); err != nil || f.delivered() != "reply "+r.ID+":reply" {
		t.Fatalf("err=%v delivered=%s", err, f.delivered())
	}

	f = newFakeFeishu()
	f.fail = func(string, string) error { return &feishu.Error{Code: 230020, Msg: "frequency limit"} }
	if err := worker(f).Work(t.Context(), deliveryJob(a, 3)); err == nil || cancelled(err) {
		t.Fatalf("rate limit should be retried: %v", err)
	}
	if err := worker(f).Work(t.Context(), deliveryJob(a, deliveryOpts.MaxAttempts)); !cancelled(err) {
		t.Fatalf("last attempt should give up: %v", err)
	}
	if last := deliveryRetry(deliveryOpts.MaxAttempts); time.Until(last) > 5*time.Minute+time.Second {
		t.Fatalf("retry backoff is not capped: %v", time.Until(last))
	}
}

// 应用换掉后，参数里的消息、卡片和 open_id 都用不了了：不请求飞书，也不重试。
func TestDeliveryStopsWhenTheAppIsReplaced(t *testing.T) {
	w, r := queuedRun(t)
	f := newFakeFeishu()
	f.app = "cli_new"
	reply := FeishuReplyArgs{RunID: r.ID, AppID: "cli_test", ReplyTo: "om_ask", CardID: "om_card", Text: "完成"}
	err := (&FeishuReplyWorker{Feishu: f, Queries: query.New(w.Pool)}).Work(t.Context(), deliveryJob(reply, 1))
	if !cancelled(err) || len(f.requests) != 0 {
		t.Fatalf("err=%v requests=%v", err, f.requests)
	}

	taskID, _, target := scheduledTask(t, w, r, tasks.Target{Type: "feishu_chat", AppID: "cli_test", ID: "oc_chat", Label: "周报群"})
	// 任务建于旧应用，执行时创建人已关联新应用：结果发不出去，但能告诉创建人。
	result := TaskResultArgs{RunID: r.ID, TaskID: taskID, Name: "周报", Target: target, OwnerOpenID: "ou_new", Text: "本周进展"}
	err = (&TaskResultWorker{Feishu: f, Queries: query.New(w.Pool), Tasks: w.Tasks}).Work(t.Context(), deliveryJob(result, 1))
	if !cancelled(err) || f.delivered() != "send ou_new "+r.ID+":notify" {
		t.Fatalf("err=%v delivered=%s", err, f.delivered())
	}
	if got := scalar(t, w.Pool, `select last_status from scheduled_tasks where id = $1`, taskID); got != "failed" {
		t.Fatalf("last_status=%s", got)
	}
}

func scheduledTask(t *testing.T, w *Worker, r *run, target tasks.Target) (taskID, openID string, _ tasks.Target) {
	t.Helper()
	owner := scalar(t, w.Pool, `insert into users (name) values ('甲') returning id`)
	openID = scalar(t, w.Pool, `select 'ou_' || gen_random_uuid()`)
	execSQL(t, w.Pool, `insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_test', 's', 'feishu', $1)`, r.AgentID)
	execSQL(t, w.Pool, `insert into feishu_accounts (user_id, app_id, open_id) values ($1, 'cli_test', $2)`, owner, openID)
	if target.Type == "feishu_user" {
		target.ID = openID
	}
	raw, _ := json.Marshal(target)
	taskID = scalar(t, w.Pool, `insert into scheduled_tasks (user_id, agent_id, name, prompt, cron, target, conversation_id, next_run_at)
 values ($1, $2, '周报', '写周报', '0 9 * * 1', $3, $4, now()) returning id`, owner, r.AgentID, raw, r.ConversationID)
	return taskID, openID, target
}

func TestTaskResultDelivery(t *testing.T) {
	chat := tasks.Target{Type: "feishu_chat", AppID: "cli_test", ID: "oc_chat", Label: "周报群"}
	self := tasks.Target{Type: "feishu_user", AppID: "cli_test", Label: "甲"}
	unreachable := func(op, _ string) error {
		if strings.HasPrefix(op, "send oc_chat") || op == "send_file oc_chat" {
			return &feishu.Error{Code: 230002, Msg: "The bot can not be outside the group."}
		}
		return nil
	}
	for _, tc := range []struct {
		name    string
		target  tasks.Target
		end     End
		fail    func(op, key string) error
		status  string
		cancel  bool
		want    string
		notice  string
		retries int
	}{
		{name: "delivered", target: chat, end: End{Text: "本周进展"}, status: "succeeded", want: "send oc_chat %[1]s:result|send_file oc_chat %[1]s:file0"},
		{
			name: "chat unreachable", target: chat, end: End{Text: "本周进展"}, fail: unreachable, status: "failed", cancel: true,
			want: "send %[2]s %[1]s:notify", notice: "结果没能发到群「周报群」",
		},
		{name: "owner unreachable", target: self, end: End{Text: "本周进展"}, fail: func(string, string) error {
			return &feishu.Error{Code: 230053, Msg: "The user has stopped the bot from sending messages."}
		}, status: "failed", cancel: true},
		{name: "run failed", target: chat, end: End{Error: DefaultUserError}, status: "failed", want: "send %[2]s %[1]s:notify", notice: DefaultUserError, retries: 1},
		{name: "aborted", target: chat, end: End{Aborted: true, Text: "写到一半"}, status: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, r := queuedRun(t)
			execSQL(t, w.Pool, `update runs set status = 'succeeded' where id = $1`, r.ID)
			taskID, openID, target := scheduledTask(t, w, r, tc.target)
			sink := &ScheduledSink{Jobs: w.Jobs, RunID: r.ID, TaskID: taskID, Name: "周报", Target: target, OwnerOpenID: openID, OwnerName: "甲"}
			if tc.end.Error == "" && !tc.end.Aborted {
				file := addFile(t, w, r, "周报.docx")
				tc.end.Files = []files.File{{ID: file.ID, Name: file.Name}}
			}
			if err := db.Tx(t.Context(), w.Pool, func(tx pgx.Tx) error { return sink.Finish(t.Context(), tx, tc.end) }); err != nil {
				t.Fatal(err)
			}
			args := jobArgs[TaskResultArgs](t, w.Pool, "task_result")
			f := newFakeFeishu()
			f.fail = tc.fail
			if tc.retries > 0 {
				f.fail = failOnce("send "+openID, r.ID+":notify", errors.New("i/o timeout"))
			}
			worker := &TaskResultWorker{Feishu: f, Queries: query.New(w.Pool), Tasks: w.Tasks}
			var err error
			for attempt := 1; attempt <= tc.retries+1; attempt++ {
				err = worker.Work(t.Context(), deliveryJob(args, attempt))
				if attempt <= tc.retries && (err == nil || cancelled(err)) {
					t.Fatalf("attempt %d should be retried: %v", attempt, err)
				}
			}
			if cancelled(err) != tc.cancel || (!tc.cancel && err != nil) {
				t.Fatalf("err=%v", err)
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
			if got := scalar(t, w.Pool, `select last_status from scheduled_tasks where id = $1`, taskID); got != tc.status {
				t.Fatalf("last_status=%s", got)
			}
			if got := scalar(t, w.Pool, `select status from runs where id = $1`, r.ID); got != string(StatusSucceeded) {
				t.Fatalf("delivery changed the run status to %s", got)
			}
		})
	}
}

// 回归：定时任务的 run 被判定中断时，以前不通知创建者，也不记任务状态。
func TestInterruptedScheduledRunReportsToOwner(t *testing.T) {
	w, r := queuedRun(t)
	taskID, openID, _ := scheduledTask(t, w, r, tasks.Target{Type: "feishu_chat", AppID: "cli_test", ID: "oc_chat", Label: "周报群"})
	r.Source = Source{Type: SourceScheduled, TaskID: taskID}
	if ok, err := w.start(t.Context(), r); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	if err := w.interrupted(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	args := jobArgs[TaskResultArgs](t, w.Pool, "task_result")
	if args.Failure != "处理到一半服务重启了，请再发一次。" || args.OwnerOpenID != openID || args.TaskID != taskID {
		t.Fatalf("args=%+v", args)
	}
}

func TestPlaceholderRetriesWithTheSameUUID(t *testing.T) {
	f := newFakeFeishu()
	f.fail = failOnce("reply", "run1:card", errors.New("i/o timeout"))
	s := NewFeishuSink(f, nil, "run1", "om_ask")
	s.Start(t.Context())
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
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
	s = NewFeishuSink(f, nil, "run2", "om_ask")
	s.Start(t.Context())
	_ = s.Drain(t.Context())
	for range placeholderTries + 2 {
		s.Event(agent.Event{Type: "text", Text: "x"}, nil)
		s.flush(t.Context())
	}
	if len(f.requests) != placeholderTries {
		t.Fatalf("requests=%v", f.requests)
	}
}
