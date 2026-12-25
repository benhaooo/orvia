package conversations

import (
	"context"
	"strings"
	"testing"
	"time"

	"orvia/internal/access"
	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/auth"
	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/files"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/runs"
	"orvia/internal/tasks"
	"orvia/internal/timeline"
)

func TestSourcesSurviveEmptyLiveBuffer(t *testing.T) {
	f := fixture(t)
	ctx := t.Context()
	jobs, err := queue.New(f.pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := runs.NewEnqueuer(f.pool, jobs, notify.New(f.pool), nil, access.New(f.pool, nil), "")
	f.exec("update conversations set kind='web' where id=$1", f.conv)
	file, err := files.New(f.pool, nil).Upload(ctx, files.Scope{ConversationID: f.conv, UserID: f.user}, "说明.txt", []byte("abc"))
	if err != nil {
		t.Fatal(err)
	}
	me := auth.User{ID: f.user, Name: "小王"}
	id, err := e.EnqueueWeb(ctx, &me, f.conv, runs.WebMessage{Files: []string{file.ID}, UI: []chat.UIState{{Values: []byte(`{"budget": 80}`), Shown: "总费用 ¥80"}}})
	if err != nil || id == "" {
		t.Fatal(id, err)
	}

	// 界面里改过的值只给模型看：和消息存在一起，下面断言时间线里的消息不带它。只有附件时，标题先用附件名。
	if got := f.id("select ui->0->'values'->>'budget' || ' ' || (select title from conversations c where c.id=m.conversation_id) from user_messages m where id=$1", id); got != "80 说明.txt" {
		t.Fatal(got)
	}

	f.exec("insert into feishu_app(agent_id,app_id,secret,edition) values($1,'cli_test','s','feishu')", f.agent)
	f.exec("insert into feishu_accounts(user_id,app_id,open_id) values($1,'cli_test','ou_test')", f.user)
	inbound := feishu.Inbound{AppID: "cli_test", ChatID: "chat", ChatType: "p2p", MessageID: "message", OpenID: "ou_test", Text: "飞书消息"}
	if err := e.EnqueueFeishu(ctx, inbound); err != nil {
		t.Fatal(err)
	}
	feishuConv := f.id("select conversation_id from user_messages where feishu_message_id='message'")

	svc := tasks.New(f.pool)
	svc.Queue = jobs
	task, err := svc.Create(ctx, tasks.CreateInput{UserID: f.user, AgentID: f.agent, Name: "日报", Prompt: "写日报", Cron: "0 9 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunNow(ctx, task); err != nil {
		t.Fatal(err)
	}
	f.exec("update users set name='新名字' where id=$1", f.user)
	f.exec("truncate live_events")
	for _, tc := range []struct{ conv, text, via string }{{f.conv, "", "web"}, {feishuConv, "飞书消息", "feishu"}, {task.ConversationID, "写日报", "schedule"}} {
		snap, err := New(f.pool, nil).Timeline(ctx, tc.conv, 20, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Items) != 1 || len(snap.Runs) != 0 || snap.Cursor != 0 {
			t.Fatal(snap)
		}
		it := snap.Items[0].(*timeline.User)
		if it.Text != tc.text || it.Name != "小王" || string(it.Via) != tc.via || it.Status != timeline.UserWaiting {
			t.Fatal(it)
		}
		if tc.via == "web" && (len(it.Files) != 1 || it.Files[0].FileID != file.ID || it.Files[0].Size != 3) {
			t.Fatal(it)
		}
	}
}

type acceptCard struct {
	svc  *actions.Service
	user string
}

func (p acceptCard) Show(ctx context.Context, s actions.ConfirmState) error {
	_, err := p.svc.DecideFromWeb(ctx, p.user, s.ActionID, string(actions.StatusConfirmed))
	return err
}
func (acceptCard) Update(context.Context, actions.ConfirmState) error { return nil }

func TestActionAnchorAndDetail(t *testing.T) {
	f := fixture(t)
	id := f.run("检查", runs.StatusSucceeded)
	f.message(id, 1, agent.RoleAssistant, `{"content":[{"type":"toolCall","id":"a","name":"one"},{"type":"toolCall","id":"b","name":"two"}]}`)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	hub := notify.New(f.pool)
	go hub.Run(ctx)
	svc := actions.New(f.pool, hub)
	for _, call := range []string{"", "b"} {
		action, status, err := svc.Request(agent.WithToolCallID(ctx, "a"), actions.Request{ToolCallID: call, RunID: id, UserID: f.user, Kind: "test", Shown: actions.Shown{Title: "允许"}, Present: acceptCard{svc, f.user}})
		if err != nil || status != actions.StatusConfirmed {
			t.Fatal(err, status)
		}
		action.Finish(ctx, actions.StatusDone, "已完成"+call)
	}
	snap := f.page(20, nil)
	if len(snap.Items) != 5 {
		t.Fatal(snap)
	}
	for i, call := range []string{"a", "b"} {
		tool := snap.Items[1+2*i].(*timeline.Tool)
		card := snap.Items[2+2*i].(*timeline.Confirm)
		want := []string{"已完成", "已完成b"}[i]
		if !strings.HasSuffix(tool.Key, "-"+call) || card.Status != actions.StatusDone || card.Detail != want {
			t.Fatal(tool, card)
		}
	}
}
