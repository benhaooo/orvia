package runs

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"orvia/internal/agent"
	"orvia/internal/chat"
	"orvia/internal/connectors"
	"orvia/internal/feishu"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/query"
)

var wiki, git = &agent.UnauthorizedError{Target: "wiki", System: "知识库"}, &agent.UnauthorizedError{Target: "git", System: "代码库"}

// stopForAuthorization 让 run 因为缺少授权而结束。
func stopForAuthorization(t *testing.T, w *Worker, r *run, missing ...*agent.UnauthorizedError) {
	t.Helper()
	targets := make([]string, len(missing))
	for i, m := range missing {
		targets[i] = m.Target
	}
	if n, err := w.q.BlockRun(t.Context(), query.BlockRunParams{ID: r.ID, Targets: targets}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err := w.finish(t.Context(), r, agent.RunResult{Text: "需要先授权", Unauthorized: missing}, nil); err != nil {
		t.Fatal(err)
	}
}

// 授权之后，只有本人刚才因此停下、后面没有别的事的那次回复才接着进行。
func TestAuthorizedContinuesTheInterruptedReply(t *testing.T) {
	for _, c := range []struct {
		name string
		// 停下之后、授权之前发生的事；返回授权的人，为空表示提问的人自己。
		before func(t *testing.T, w *Worker, r *run) string
		target string
		resume bool
	}{
		{name: "ready", resume: true},
		{name: "another system", target: "git"},
		{name: "another member", before: func(t *testing.T, w *Worker, _ *run) string {
			return scalar(t, w.Pool, `insert into users(name) values('乙') returning id`)
		}},
		{name: "disabled member", before: func(t *testing.T, w *Worker, _ *run) string {
			execSQL(t, w.Pool, `update users set status='disabled'`)
			return ""
		}},
		{name: "too long ago", before: func(t *testing.T, w *Worker, _ *run) string {
			execSQL(t, w.Pool, `update runs set finished_at=now()-interval '31 minutes'`)
			return ""
		}},
		{name: "asked something else since", before: func(t *testing.T, w *Worker, r *run) string {
			ask(t, w, r.ConversationID, r.UserID, "换个问题")
			if err := w.finish(t.Context(), begin(t, w, r.ConversationID), agent.RunResult{Text: "好"}, nil); err != nil {
				t.Fatal(err)
			}
			return ""
		}},
		{name: "a message is waiting", before: func(t *testing.T, w *Worker, r *run) string {
			ask(t, w, r.ConversationID, r.UserID, "在吗")
			return ""
		}},
		{name: "deleted conversation", before: func(t *testing.T, w *Worker, _ *run) string {
			execSQL(t, w.Pool, `update conversations set deleted_at=now()`)
			return ""
		}},
		{name: "scheduled task", before: func(t *testing.T, w *Worker, _ *run) string {
			execSQL(t, w.Pool, `update conversations set kind='scheduled'`)
			return ""
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w, r := started(t)
			stopForAuthorization(t, w, r, wiki)
			e := stopFixture(t, w)
			who, target := "", "wiki"
			if c.before != nil {
				who = c.before(t, w, r)
			}
			if who == "" {
				who = r.UserID
			}
			if c.target != "" {
				target = c.target
			}
			count := func() string {
				return scalar(t, w.Pool, `select count(*)::text from user_messages where via='authorization'`)
			}
			jobs := countJobs(t, w.Pool, "user_messages")
			if got := e.Authorized(t.Context(), who, target); got != c.resume {
				t.Fatalf("resumed %v", got)
			}
			if !c.resume {
				if count() != "0" || countJobs(t, w.Pool, "user_messages") != jobs {
					t.Fatal("continued")
				}
				return
			}
			if got := scalar(t, w.Pool, `select concat_ws(' ', text, status, user_id=$1, user_name) from user_messages where via='authorization'`, r.UserID); got != resumeText+" pending t 甲" {
				t.Fatal(got)
			}
			if n := countJobs(t, w.Pool, "user_messages"); n != jobs+1 {
				t.Fatalf("%d jobs", n)
			}
			if e.Authorized(t.Context(), who, target) || count() != "1" {
				t.Fatal("continued twice")
			}
		})
	}
}

// 同时缺几个系统时，全部授权后才接着回答；几个授权几乎同时完成，也只补一条消息。
func TestWaitsForEveryAuthorization(t *testing.T) {
	w, r := started(t)
	stopForAuthorization(t, w, r, wiki, git)
	e := stopFixture(t, w)
	if e.Authorized(t.Context(), r.UserID, "git") {
		t.Fatal("continued without the other one")
	}
	if got := scalar(t, w.Pool, `select blocked_on::text from runs`); got != "{wiki}" {
		t.Fatal(got)
	}
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() { e.Authorized(t.Context(), r.UserID, "wiki") })
	}
	all.Wait()
	if got := scalar(t, w.Pool, `select count(*) || ' ' || (select blocked_on is null from runs) from user_messages where via='authorization'`); got != "1 true" {
		t.Fatal(got)
	}
}

// 系统补的消息不在飞书里，机器人接着回复被打断的那次提问，中间又缺一次授权也一样。
func TestBotKeepsReplyingToTheInterruptedQuestion(t *testing.T) {
	w, m := queued(t)
	conv := m.ConversationID
	execSQL(t, w.Pool, `update conversations set kind='feishu_group', external_id='oc', user_id=null`)
	execSQL(t, w.Pool, `update user_messages set feishu_message_id='om_1'`)
	ask(t, w, conv, m.UserID, "补充一句")
	execSQL(t, w.Pool, `update user_messages set feishu_message_id='om_2' where text='补充一句'`)
	e := stopFixture(t, w)
	for range 2 {
		r := begin(t, w, conv)
		if err := w.prepare(t.Context(), r); err != nil {
			t.Fatal(err)
		}
		if r.card == nil || r.card.replyTo != "om_1" {
			t.Fatalf("replies to %+v", r.card)
		}
		stopForAuthorization(t, w, r, wiki)
		if !e.Authorized(t.Context(), m.UserID, "wiki") {
			t.Fatal("did not continue")
		}
	}
	// 网页会话里没有可以回复的飞书消息。
	execSQL(t, w.Pool, `update conversations set kind='web', external_id=null`)
	r := begin(t, w, conv)
	if err := w.prepare(t.Context(), r); err != nil || r.card != nil {
		t.Fatal(r.card, err)
	}
}

// 链接只交给要授权的人：网页和飞书私聊写在回复里，群聊私聊发卡片，定时任务两样都有。没有发出去的卡片不说发了。
func TestWhereTheAuthorizationLinkGoes(t *testing.T) {
	w, r := started(t)
	box := crypto.New("test")
	execSQL(t, w.Pool, `insert into feishu_app(app_id,secret,edition,agent_id) select 'cli',$1,'feishu',id from agents`, box.Encrypt("s"))
	w.Feishu = feishu.NewService(w.Pool, box)
	w.Auth = feishu.NewUserAuth(w.Pool, box, w.Feishu, "https://orvia.test", nil)
	w.Connectors = connectors.New(w.Pool, box, "https://orvia.test")
	var cards []string
	reachable := true
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"code":0,"tenant_access_token":"t","expire":7200,"data":{"message_id":"om"}}`
		if req.URL.Query().Get("receive_id_type") == "open_id" {
			raw, _ := io.ReadAll(req.Body)
			cards = append(cards, string(raw))
			if !reachable {
				body = `{"code":230013,"msg":"Bot has NO availability to this user."}`
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})
	const wikiLink = "[去授权](https://orvia.test/api/connectors/oauth/start?s="
	feishuMissing := &agent.UnauthorizedError{Target: feishu.AuthTarget, System: "飞书", Hint: "请管理员开通。"}
	for _, c := range []struct {
		name    string
		kind    chat.Kind
		openID  string
		missing []*agent.UnauthorizedError
		// 飞书不让机器人私聊他。
		blocked bool
		// 紧接着上一种情况。
		justAfter bool
		starts    string
		ends      string
		links     int
		cards     int
	}{
		{name: "web", kind: chat.KindWeb, openID: "ou_web", missing: []*agent.UnauthorizedError{wiki}, starts: "需要先授权「知识库」：" + wikiLink, ends: ")。授权后我会接着回答。", links: 1},
		{name: "Feishu DM", kind: chat.KindFeishuP2P, openID: "ou_dm", missing: []*agent.UnauthorizedError{feishuMissing}, starts: "需要先授权「飞书」：[去授权](https://orvia.test/api/feishu/oauth/start?s=", ends: "授权后我会接着回答。请管理员开通。", links: 1},
		{name: "several", kind: chat.KindWeb, missing: []*agent.UnauthorizedError{wiki, git}, starts: "需要先授权下面几个系统：\n\n- 「知识库」：" + wikiLink, ends: ")\n\n授权后我会接着回答。", links: 2},
		{name: "group", kind: chat.KindFeishuGroup, openID: "ou_group", missing: []*agent.UnauthorizedError{wiki, git}, starts: "需要先授权「知识库」「代码库」，授权卡片已经私聊发给你了。授权后我会接着回答。", cards: 1},
		{name: "group again", justAfter: true, kind: chat.KindFeishuGroup, openID: "ou_group", missing: []*agent.UnauthorizedError{wiki, git}, starts: "需要先授权「知识库」「代码库」，授权卡片已经私聊发给你了。授权后我会接着回答。"},
		{name: "group, another system", justAfter: true, kind: chat.KindFeishuGroup, openID: "ou_group", missing: []*agent.UnauthorizedError{git}, starts: "需要先授权「代码库」，授权卡片已经私聊发给你了。", cards: 1},
		{name: "group, unreachable", kind: chat.KindFeishuGroup, openID: "ou_far", missing: []*agent.UnauthorizedError{wiki}, blocked: true, starts: "需要先授权「知识库」，但授权卡片没能私聊发给你。", cards: 1},
		{name: "scheduled", kind: chat.KindScheduled, openID: "ou_owner", missing: []*agent.UnauthorizedError{wiki}, starts: "需要先授权「知识库」：" + wikiLink, ends: "授权后可以在「定时任务」里再运行一次。", links: 1, cards: 1},
		// 回归：以前没有关联飞书的创建人也被告知「已经私聊提醒」。
		{name: "scheduled, not linked", kind: chat.KindScheduled, missing: []*agent.UnauthorizedError{wiki}, starts: "需要先授权「知识库」：" + wikiLink, ends: "授权后可以在「定时任务」里再运行一次。", links: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			cards, reachable = nil, !c.blocked
			// 重新读配置会清空冷却时间。
			if !c.justAfter {
				if err := w.Feishu.Reload(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			r.conv.Kind = string(c.kind)
			text, err := w.askAuthorization(t.Context(), r, c.openID, c.missing)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(text, c.starts) || !strings.HasSuffix(text, c.ends) || strings.Count(text, "[去授权]") != c.links {
				t.Errorf("text = %s", text)
			}
			if len(cards) != c.cards {
				t.Fatalf("%d cards sent", len(cards))
			}
			if c.links == 0 && strings.Contains(text, "http") {
				t.Errorf("the link is visible to the whole group: %s", text)
			}
			want, _ := json.Marshal(targetsOf(c.missing))
			if got := scalar(t, w.Pool, `select to_json(blocked_on)::text from runs`); got != string(want) {
				t.Errorf("blocked on %s, want %s", got, want)
			}
			for _, card := range cards {
				if !strings.Contains(card, `"receive_id":"`+c.openID+`"`) || strings.Count(card, "oauth/start?s=") != len(c.missing) {
					t.Errorf("card = %s", card)
				}
			}
		})
	}
}

func targetsOf(missing []*agent.UnauthorizedError) []string {
	out := make([]string, len(missing))
	for i, m := range missing {
		out[i] = m.Target
	}
	return out
}

// 定时任务缺少授权时记为失败，写明缺哪个；结果要发到飞书的，另外通知创建人。
func TestScheduledRunFailsWithoutAuthorization(t *testing.T) {
	for deliverTo, notices := range map[string]int{"web": 0, "feishu_dm": 1} {
		t.Run(deliverTo, func(t *testing.T) {
			w, r := started(t)
			execSQL(t, w.Pool, `update conversations set kind='scheduled'`)
			execSQL(t, w.Pool, `insert into scheduled_tasks(user_id,agent_id,name,prompt,cron,deliver_to,conversation_id,next_run_at) select $1,agent_id,'日报','写日报','0 9 * * *',$2,id,now() from conversations`, r.UserID, deliverTo)
			r.conv.Kind = string(chat.KindScheduled)
			if err := w.prepare(t.Context(), r); err != nil {
				t.Fatal(err)
			}
			stopForAuthorization(t, w, r, wiki)
			assertState(t, w, r.ID, chat.RunFailed, 1)
			const why = "需要先授权「知识库」，这次没有完成。授权后可以在「定时任务」里再运行一次。"
			if got := scalar(t, w.Pool, `select user_error || blocked_on::text from runs`); got != why+"{wiki}" || notice(t, w.Pool, r.ID) != why {
				t.Fatal(got)
			}
			if n := countJobs(t, w.Pool, "task_result"); n != notices {
				t.Fatalf("%d notices", n)
			}
			if notices > 0 && jobArgs[TaskResultArgs](t, w.Pool, "task_result").Failure != why {
				t.Fatal("the owner is not told why")
			}
		})
	}
}

// 进程被强制结束时，等员工决定的卡片没有 worker 在等了：结束遗留的 run 时一起取消，之后点了也不会执行。
func TestLeftoverRunCancelsItsCard(t *testing.T) {
	w, r := started(t)
	id := scalar(t, w.Pool, `insert into confirmations(run_id,after_call_id,items) values($1,'a','[{"callId":"a","title":"发送","body":""}]') returning id`, r.ID)
	if err := w.endLeftover(t.Context(), r.ConversationID); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, w.Pool, `select status || ' ' || (select data->'item'->>'status' from live_events where data->'item'->>'key'='confirm-'||c.id) from confirmations c`); got != "cancelled cancelled" {
		t.Fatal(got)
	}
	if ok, err := w.Confirmations.DecideFromWeb(t.Context(), r.UserID, id, "confirmed"); err != nil || ok {
		t.Fatal(ok, err)
	}
}

// 回归：没记下在等哪些授权时，以前只写日志，照样给出链接。结束时没有要等的，就当作都授权了，立刻接着回答，又停在同一处。
func TestNoLinkWithoutRecordingWhatTheRunWaitsFor(t *testing.T) {
	w, r := started(t)
	w.Connectors = connectors.New(w.Pool, crypto.New("test"), "https://orvia.test")
	r.conv.Kind = string(chat.KindFeishuGroup)
	execSQL(t, w.Pool, `alter table runs add constraint reject_block check (blocked_on is null)`)
	// 测试没有接入飞书，发卡片会先报 ErrNotConfigured；这里要在发卡片之前就停下。
	if text, err := w.askAuthorization(t.Context(), r, "ou_1", []*agent.UnauthorizedError{wiki}); err == nil || !strings.Contains(err.Error(), "reject_block") || text != "" {
		t.Fatalf("%q %v", text, err)
	}
	execSQL(t, w.Pool, `alter table runs drop constraint reject_block`)
	execSQL(t, w.Pool, `update runs set status='aborted'`)
	if text, err := w.askAuthorization(t.Context(), r, "ou_1", []*agent.UnauthorizedError{wiki}); err == nil || !strings.Contains(err.Error(), "affected 0 rows") || text != "" {
		t.Fatalf("%q %v", text, err)
	}
}

// 回归：补消息的事务没能提交时，以前仍告诉员工「会接着回答」。
func TestRolledBackContinuationIsNotPromised(t *testing.T) {
	w, r := started(t)
	stopForAuthorization(t, w, r, wiki)
	// 约束触发器推迟到提交时才执行，所以事务里的每一步都成功，只有提交失败。
	execSQL(t, w.Pool, `create function refuse() returns trigger language plpgsql as $$ begin raise exception 'refused at commit'; end $$`)
	execSQL(t, w.Pool, `create constraint trigger refuse after insert on user_messages deferrable initially deferred for each row execute function refuse()`)
	e := stopFixture(t, w)
	if e.Authorized(t.Context(), r.UserID, "wiki") {
		t.Fatal("promised to continue")
	}
	if got := scalar(t, w.Pool, `select blocked_on::text || (select count(*) from user_messages where via='authorization') from runs`); got != "{wiki}0" {
		t.Fatal(got)
	}
	execSQL(t, w.Pool, `drop trigger refuse on user_messages`)
	if !e.Authorized(t.Context(), r.UserID, "wiki") {
		t.Fatal("did not continue")
	}
}
