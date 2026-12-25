package runs

import (
	"context"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"orvia/internal/chat"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/tasks"
)

// 同一成员连续发的几条消息一起处理，先发的在前。
func TestConsecutiveMessagesShareOneRun(t *testing.T) {
	w, m := queued(t)
	conv := m.ConversationID
	ask(t, w, conv, m.UserID, "第二句")
	ask(t, w, conv, m.UserID, "第三句")
	var models requestLog
	addDefaultModel(t, w, models.server(t).URL)
	work(t, w, conv)
	if got := outcome(t, w, conv); got != "你好:accepted succeeded, 第二句:accepted succeeded, 第三句:accepted succeeded" {
		t.Fatal(got)
	}
	body := models.last()
	if a, b, c := strings.Index(body, "你好"), strings.Index(body, "第二句"), strings.Index(body, "第三句"); len(models.bodies) != 1 || a < 0 || a > b || b > c {
		t.Fatalf("%d calls, last: %s", len(models.bodies), body)
	}
	// 另外两条消息的任务发现没有等待的消息，直接结束。
	work(t, w, conv)
	work(t, w, conv)
	if got := scalar(t, w.Pool, `select count(*)::text from runs`); got != "1" {
		t.Fatalf("%s runs", got)
	}
}

// 群聊里几个人交错发言时，各人的消息分开处理，先开口的先处理；回复途中也不接收别人的消息。
func TestGroupMembersTakeTurns(t *testing.T) {
	w, m := queued(t)
	conv, first := m.ConversationID, m.UserID
	execSQL(t, w.Pool, `update conversations set kind='feishu_group', external_id='oc', user_id=null`)
	second := scalar(t, w.Pool, `insert into users(name) values('乙') returning id`)
	ask(t, w, conv, second, "乙一")
	ask(t, w, conv, first, "甲二")
	r := begin(t, w, conv)
	ask(t, w, conv, first, "甲三")
	if got := w.acceptMore(t.Context(), r); len(got) != 1 || got[0].Text != "甲三" {
		t.Fatalf("accepted %v", got)
	}
	if got := outcome(t, w, conv); got != "你好:accepted running, 乙一:pending, 甲二:accepted running, 甲三:accepted running" {
		t.Fatal(got)
	}
	if _, err := w.q.FinishRun(t.Context(), query.FinishRunParams{ID: r.ID, Status: string(chat.RunSucceeded)}); err != nil {
		t.Fatal(err)
	}
	if next := begin(t, w, conv); next.UserID != second || len(next.messages) != 1 {
		t.Fatalf("next run: %+v", next)
	}
}

// 定时任务每次触发单独执行一次，不合在一起。
func TestScheduledTriggersRunSeparately(t *testing.T) {
	w, m := queued(t)
	conv := m.ConversationID
	var ag string
	if err := w.Pool.QueryRow(t.Context(), `update conversations set kind='scheduled' returning agent_id`).Scan(&ag); err != nil {
		t.Fatal(err)
	}
	execSQL(t, w.Pool, `insert into scheduled_tasks(user_id,agent_id,name,prompt,cron,deliver_to,conversation_id,next_run_at) values($1,$2,'日报','写日报','0 9 * * *','web',$3,now())`, m.UserID, ag, conv)
	ask(t, w, conv, m.UserID, "第二次")
	execSQL(t, w.Pool, `update user_messages set via=$1`, string(chat.ViaSchedule))
	var models requestLog
	addDefaultModel(t, w, models.server(t).URL)
	if err := w.Work(t.Context(), job(conv)); !snoozed(err) {
		t.Fatalf("the second trigger was left behind: %v", err)
	}
	if got := outcome(t, w, conv); got != "你好:accepted succeeded, 第二次:pending" {
		t.Fatal(got)
	}
	if body := models.last(); !strings.Contains(body, "这是定时任务「日报」的自动运行") || !strings.Contains(body, "结果只留在网页。") {
		t.Fatalf("not told it is a scheduled task: %s", body)
	}
	work(t, w, conv)
	if got := outcome(t, w, conv); got != "你好:accepted succeeded, 第二次:accepted succeeded" || scalar(t, w.Pool, `select count(*)::text from runs`) != "2" {
		t.Fatal(got)
	}

	// 回复途中到点了，这次触发也留给下一个 run。
	ask(t, w, conv, m.UserID, "第三次")
	execSQL(t, w.Pool, `update user_messages set via=$1`, string(chat.ViaSchedule))
	r := begin(t, w, conv)
	r.task = &tasks.Task{}
	ask(t, w, conv, m.UserID, "第四次")
	execSQL(t, w.Pool, `update user_messages set via=$1`, string(chat.ViaSchedule))
	if got := w.acceptMore(t.Context(), r); len(got) != 0 {
		t.Fatalf("accepted %v", got)
	}
}

// 定时任务刚开始执行就被停止，按「已停止」收尾，不算失败。
func TestStopRightAfterAScheduledRunStarts(t *testing.T) {
	w, m := queued(t)
	conv := m.ConversationID
	execSQL(t, w.Pool, `update conversations set kind='scheduled'`)
	execSQL(t, w.Pool, `insert into scheduled_tasks(user_id,agent_id,name,prompt,cron,deliver_to,conversation_id,next_run_at) select $1,agent_id,'日报','写日报','0 9 * * *','web',id,now() from conversations`, m.UserID)
	r := begin(t, w, conv)
	ctx, stop := context.WithCancelCause(t.Context())
	stop(errStopped)
	if err := w.execute(ctx, r); err != nil {
		t.Fatal(err)
	}
	assertState(t, w, r.ID, chat.RunAborted, 1)
	if msg := notice(t, w.Pool, r.ID); msg != "已停止" {
		t.Fatalf("message=%q", msg)
	}
}

// 任务做完最后一次检查之后，消息才提交：那时会话锁可能还没放开，它自己的任务要等一等再来，不能就此结束。
func TestMessageSentAfterTheLastCheck(t *testing.T) {
	w, m := queued(t)
	conv := m.ConversationID
	var models requestLog
	addDefaultModel(t, w, models.server(t).URL)
	unlock, err := w.lock(t.Context(), conv)
	if err != nil || unlock == nil {
		t.Fatal("lock", err)
	}
	if err := w.Work(t.Context(), job(conv)); !snoozed(err) {
		t.Fatalf("a busy conversation: %v", err)
	}
	if got := outcome(t, w, conv); got != "你好:pending" {
		t.Fatal(got)
	}
	unlock()
	work(t, w, conv)
	if got := outcome(t, w, conv); got != "你好:accepted succeeded" {
		t.Fatal(got)
	}
}

// 几个人不停地发消息，每条消息的任务同时抢着处理：任务都结束后，不能还有消息在等待。
func TestNoMessageIsLeftWaiting(t *testing.T) {
	t.Parallel()
	w, m := queued(t)
	conv := m.ConversationID
	execSQL(t, w.Pool, `update conversations set kind='feishu_group', external_id='oc', user_id=null`)
	execSQL(t, w.Pool, `delete from user_messages`)
	var models requestLog
	addDefaultModel(t, w, models.server(t).URL)
	members := []string{m.UserID, scalar(t, w.Pool, `insert into users(name) values('乙') returning id`), scalar(t, w.Pool, `insert into users(name) values('丙') returning id`)}
	var all sync.WaitGroup
	for i := range 30 {
		all.Go(func() {
			time.Sleep(rand.N(600 * time.Millisecond))
			// 消息提交时，它的任务同时进入队列。
			ask(t, w, conv, members[i%len(members)], "问")
			for {
				err := w.Work(t.Context(), job(conv))
				if err == nil {
					return
				}
				if !snoozed(err) {
					t.Error(err)
					return
				}
				time.Sleep(rand.N(20 * time.Millisecond))
			}
		})
	}
	all.Wait()
	if got := scalar(t, w.Pool, `select count(*) filter (where m.status='accepted' and r.status='succeeded')::text from user_messages m left join runs r on r.id=m.run_id`); got != "30" {
		t.Fatalf("%s of 30 messages answered", got)
	}
	if n := scalar(t, w.Pool, `select count(*)::text from runs r where not exists (select 1 from user_messages m where m.run_id=r.id)`); n != "0" {
		t.Fatalf("%s runs without a message", n)
	}
	if _, err := w.q.NextMessage(t.Context(), conv); !db.NoRows(err) {
		t.Fatal(err)
	}
}
