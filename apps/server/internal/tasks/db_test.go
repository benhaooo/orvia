package tasks

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"orvia/internal/chat"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

type fixture struct {
	t     *testing.T
	pool  *db.Pool
	s     *Service
	agent string
	user  string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := dbtest.Pool(t)
	f := &fixture{t: t, pool: pool, s: New(pool)}
	f.agent = f.scalar(`insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	f.user = f.scalar(`insert into users (name) values ('甲') returning id`)
	return f
}

func (f *fixture) scalar(sql string, args ...any) string {
	f.t.Helper()
	var v string
	if err := f.pool.QueryRow(f.t.Context(), sql, args...).Scan(&v); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *fixture) create(userID, name string, target Target) *Task {
	f.t.Helper()
	t, err := f.s.Create(f.t.Context(), CreateInput{UserID: userID, AgentID: f.agent, Name: name, Prompt: "p", Cron: "0 9 * * *", Target: target})
	if err != nil {
		f.t.Fatal(err)
	}
	return t
}

func TestDisabledOwnersTasksDoNotRun(t *testing.T) {
	f := newFixture(t)
	task := f.create(f.user, "n", Target{DeliverTo: DeliverWeb})
	f.exec(`update scheduled_tasks set next_run_at = now() - interval '1 minute'`)
	f.exec(`update users set status = 'disabled'`)

	due := func() (string, error) {
		var id string
		err := db.Tx(t.Context(), f.pool, func(tx pgx.Tx) error {
			row, err := query.New(tx).NextDueTask(t.Context())
			id = row.ID
			return err
		})
		return id, err
	}
	if id, err := due(); !db.NoRows(err) {
		t.Fatalf("a disabled owner's task is due: %s %v", id, err)
	}
	f.exec(`update users set status = 'active'`)
	if id, err := due(); err != nil || id != task.ID {
		t.Fatalf("an active owner's task: %s %v", id, err)
	}
}

// 任务列表里的「上次运行」就是任务会话里最近的 run，正在执行的也算。
func TestListsShowTheLatestRun(t *testing.T) {
	f := newFixture(t)
	other := f.scalar(`insert into users (name) values ('乙') returning id`)
	chatID, chatName := "oc_1", "周报群"
	mine := f.create(f.user, "我的", Target{DeliverTo: DeliverGroup, ChatID: &chatID, ChatName: &chatName})
	f.create(other, "别人的", Target{DeliverTo: DeliverDM})

	last := func() *LastRun {
		t.Helper()
		list, err := f.s.List(t.Context(), f.user)
		if err != nil || len(list) != 1 || list[0].ID != mine.ID || list[0].Target.Describe() != "发到飞书群「周报群」" {
			t.Fatalf("%v %v", list, err)
		}
		return list[0].LastRun
	}
	if got := last(); got != nil {
		t.Fatalf("last run of a new task: %+v", got)
	}
	run := func(status chat.RunStatus, minutesAgo int, deliveryError *string) {
		f.exec(`insert into runs (conversation_id, agent_id, user_id, status, started_at, delivery_error) values ($1, $2, $3, $4, now() - make_interval(mins => $5), $6)`,
			mine.ConversationID, f.agent, f.user, string(status), minutesAgo, deliveryError)
	}
	why := "没送到"
	run(chat.RunFailed, 30, nil)
	run(chat.RunSucceeded, 10, &why)
	run(chat.RunFailed, 20, nil)
	if got := last(); got == nil || got.Status != chat.RunSucceeded || got.DeliveryError == nil || *got.DeliveryError != why {
		t.Fatalf("last run: %+v", got)
	}
	run(chat.RunRunning, 0, nil)
	if got := last(); got == nil || got.Status != chat.RunRunning || got.DeliveryError != nil {
		t.Fatalf("last run: %+v", got)
	}

	all, err := f.s.ListAll(t.Context())
	if err != nil || len(all) != 2 || all[0].OwnerName != "乙" || all[0].LastRun != nil || all[1].OwnerName != "甲" || all[1].LastRun == nil {
		t.Fatalf("all tasks: %+v %v", all, err)
	}
}

func TestOnlyGroupTasksHaveAChat(t *testing.T) {
	f := newFixture(t)
	chatID, chatName := "oc_1", "周报群"
	for _, target := range []Target{
		{DeliverTo: DeliverGroup},
		{DeliverTo: DeliverGroup, ChatID: &chatID},
		{DeliverTo: DeliverWeb, ChatID: &chatID, ChatName: &chatName},
		{DeliverTo: DeliverDM, ChatName: &chatName},
	} {
		_, err := f.s.Create(t.Context(), CreateInput{UserID: f.user, AgentID: f.agent, Name: "n", Prompt: "p", Cron: "0 9 * * *", Target: target})
		if err == nil {
			t.Errorf("accepted %+v", target)
		}
	}
}
