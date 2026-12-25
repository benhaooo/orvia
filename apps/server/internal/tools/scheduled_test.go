package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"orvia/internal/actions"
	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/notify"
	"orvia/internal/tasks"
)

// agree 像员工一样，看到确认卡片就同意，并记下最后一张卡片的内容。
type agree struct {
	actions *actions.Service
	userID  string
	body    string
}

func (a *agree) Show(ctx context.Context, s actions.ConfirmState) error {
	a.body = s.Body
	_, err := a.actions.DecideFromWeb(ctx, a.userID, s.ActionID, string(actions.StatusConfirmed))
	return err
}

func (a *agree) Update(context.Context, actions.ConfirmState) error { return nil }

func TestCreateScheduledTaskDelivery(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	scalar := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	box := crypto.New("test")
	fs := feishu.NewService(pool, box)
	hub := notify.New(pool)
	go hub.Run(ctx)
	acts := actions.New(pool, hub)
	d := &Deps{Pool: pool, Feishu: fs, Auth: feishu.NewUserAuth(pool, box, fs, "https://orvia.test", nil), Actions: acts, Tasks: tasks.New(pool)}
	agentID := scalar(`insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	userID := scalar(`insert into users (name) values ('甲') returning id`)
	conv := scalar(`insert into conversations (agent_id, kind, user_id) values ($1, 'web', $2) returning id`, agentID, userID)
	runID := scalar(`insert into runs (conversation_id, agent_id, user_id, status) values ($1, $2, $3, 'running') returning id`, conv, agentID, userID)
	card := &agree{actions: acts, userID: userID}
	c := &Context{RunID: runID, AgentID: agentID, ConversationID: conv, Kind: chat.KindWeb, UserID: userID, UserName: "甲", Confirm: card}
	create := func(deliverTo string) error {
		args, _ := json.Marshal(map[string]string{"name": "日报", "instruction": "写日报", "cron": "0 9 * * *", "deliver_to": deliverTo})
		_, err := createScheduledTask(c, d).Execute(ctx, args)
		return err
	}
	count := func() string { return scalar(`select count(*)::text from scheduled_tasks`) }

	// 企业没有接入飞书，或员工没有关联飞书，都能创建只留在网页的任务；选了飞书时告诉模型可以改用 web。
	for _, to := range []string{"me", "group", "current_group"} {
		if err := create(to); err == nil || !strings.Contains(err.Error(), "企业没有接入飞书") || !strings.Contains(err.Error(), "deliver_to 改为 web") {
			t.Fatalf("%s without a Feishu app: %v", to, err)
		}
	}
	scalar(`insert into feishu_app (app_id, secret, edition, agent_id) values ('cli_test', $1, 'feishu', $2) returning app_id`, box.Encrypt("s"), agentID)
	if err := fs.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{"me", "group", "current_group"} {
		if err := create(to); err == nil || !strings.Contains(err.Error(), "还没有关联飞书") || !strings.Contains(err.Error(), "https://orvia.test/me") || !strings.Contains(err.Error(), "deliver_to 改为 web") {
			t.Fatalf("%s by a member without Feishu: %v", to, err)
		}
	}
	if count() != "0" {
		t.Fatal("a refused task was created")
	}
	if err := create("web"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(card.body, "**结果**：只留在网页\n") {
		t.Fatalf("card: %s", card.body)
	}
	if got := scalar(`select deliver_to from scheduled_tasks`); got != "web" {
		t.Fatal(got)
	}

	c.FeishuOpenID = "ou_1"
	if err := create("current_group"); err == nil || !strings.Contains(err.Error(), "当前不在飞书群里") {
		t.Fatalf("current_group outside a group: %v", err)
	}
	if err := create("me"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(card.body, "**结果**：发到飞书私聊\n") || scalar(`select string_agg(deliver_to, ' ' order by created_at) from scheduled_tasks`) != "web feishu_dm" {
		t.Fatalf("card: %s", card.body)
	}

	// 列表说明结果去了哪里，以及上次有没有送达。
	scalar(`insert into runs (conversation_id, agent_id, user_id, status, delivery_error)
 select conversation_id, agent_id, user_id, 'succeeded', '没有关联飞书' from scheduled_tasks where deliver_to = 'feishu_dm' returning id`)
	res, err := listScheduledTasks(c, d).Execute(ctx, json.RawMessage(`{}`))
	if err != nil || !strings.Contains(res.Text, "结果只留在网页") || !strings.Contains(res.Text, "结果发到飞书私聊") || !strings.Contains(res.Text, "（没送达：没有关联飞书）") {
		t.Fatalf("%v %v", res, err)
	}
}
