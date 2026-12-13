package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"orvia/internal/actions"
	"orvia/internal/agent"
	"orvia/internal/tasks"
)

func when(t *time.Time) string {
	if t == nil {
		return "—"
	}
	s := t.In(shanghai)
	return fmt.Sprintf("%d/%d周%s %02d:%02d", int(s.Month()), s.Day(), weekdays[s.Weekday()], s.Hour(), s.Minute())
}

func actionsRequest(c *Context, kind string, payload map[string]any, title, body string) actions.Request {
	return actions.Request{
		TenantID: c.TenantID, RunID: c.RunID, UserID: c.UserID, Kind: kind, Payload: payload,
		Shown: actions.Shown{Title: title, Body: body}, Present: c.Confirm,
	}
}

func createScheduledTask(c *Context, d *Deps) *agent.Tool {
	return &agent.Tool{
		Name: "create_scheduled_task",
		Description: "Create a task that runs on a schedule as the current user (with their permissions) and sends the result to Feishu, e.g. a daily summary of a group chat. " +
			"The user confirms before it is created.",
		Parameters: agent.ObjectSchema(agent.Schema{
			"name": agent.StringProp("Short name, e.g. 每日 test 群总结"),
			"instruction": agent.StringProp("What to do each time, written in full as if the user asked it then (it runs with no one to ask), " +
				"e.g. 读取「test」群过去 24 小时的聊天记录，总结讨论要点、待办和负责人"),
			"cron": agent.StringProp("5-field cron in Beijing time, e.g. '0 9 * * *' daily 9:00, '0 9 * * 1-5' weekdays, '0 18 * * 5' Fridays 18:00"),
			"deliver_to": agent.EnumProp("Where results go: the user's Feishu DM (me), a group the bot is in (group, give group_name), or this group chat (current_group)",
				"me", "group", "current_group"),
			"group_name": agent.Schema{"type": "string"},
		}, "name", "instruction", "cron", "deliver_to"),
		Sequential: true,
		Execute: run(func(ctx context.Context, p struct {
			Name        string `json:"name"`
			Instruction string `json:"instruction"`
			Cron        string `json:"cron"`
			DeliverTo   string `json:"deliver_to"`
			GroupName   string `json:"group_name"`
		},
		) (agent.Result, error) {
			f := c.Feishu
			if f == nil || c.UserID == "" {
				// 定时任务结果需投递到飞书，因此创建前要求用户已关联飞书账号。
				return agent.Result{}, noFeishu(c, d)
			}
			var target tasks.Target
			switch p.DeliverTo {
			case "me":
				target = tasks.Target{Type: "feishu_user", AppID: f.AppID, ID: f.OpenID, Label: c.UserName}
			case "current_group":
				if c.Kind != "feishu_group" || c.FeishuChatID == "" {
					return agent.Result{}, errors.New("当前不在飞书群里，请说明发到哪个群")
				}
				label := d.Feishu.ChatName(ctx, f.AppID, c.FeishuChatID)
				if label == "" {
					label = "当前群"
				}
				target = tasks.Target{Type: "feishu_chat", AppID: f.AppID, ID: c.FeishuChatID, Label: label}
			default:
				if p.GroupName == "" {
					return agent.Result{}, errors.New("请说明发到哪个群")
				}
				var exact, partial []struct{ id, name string }
				for _, ch := range d.Feishu.BotChats(ctx, f.AppID) {
					if ch.Name == p.GroupName {
						exact = append(exact, struct{ id, name string }{ch.ChatID, ch.Name})
					} else if strings.Contains(ch.Name, p.GroupName) {
						partial = append(partial, struct{ id, name string }{ch.ChatID, ch.Name})
					}
				}
				hits := exact
				if len(hits) == 0 {
					hits = partial
				}
				if len(hits) == 0 {
					return agent.Result{}, fmt.Errorf("机器人不在名字包含「%s」的群里，需要先把机器人拉进群", p.GroupName)
				}
				if len(hits) > 1 {
					names := make([]string, len(hits))
					for i, h := range hits {
						names[i] = "「" + h.name + "」"
					}
					return agent.Result{}, fmt.Errorf("有多个群匹配：%s，请说明是哪一个", strings.Join(names, "、"))
				}
				target = tasks.Target{Type: "feishu_chat", AppID: f.AppID, ID: hits[0].id, Label: hits[0].name}
			}

			next, err := tasks.Validate(p.Cron)
			if err != nil {
				return agent.Result{}, err
			}
			times := make([]string, len(next))
			for i := range next {
				times[i] = when(&next[i])
			}
			body := fmt.Sprintf("**名称**：%s\n**时间**：%s（接下来：%s）\n**结果发到**：%s\n**每次做什么**：\n%s\n\n以你的飞书权限运行，可以随时在网页的「定时任务」里暂停或删除。",
				p.Name, tasks.DescribeCron(p.Cron), strings.Join(times, "，"), target.Describe(), quote(p.Instruction))
			act, decision, err := d.Actions.Request(ctx, actionsRequest(c, "create_scheduled_task",
				map[string]any{"name": p.Name, "cron": p.Cron, "target": target}, "创建定时任务", body))
			if err != nil {
				return agent.Result{}, err
			}
			if decision != actions.StatusConfirmed {
				msg := "用户没有确认，没有创建。"
				if decision == actions.StatusCancelled {
					msg = "用户取消了，没有创建。"
				}
				return agent.Text(msg, map[string]any{"decision": decision})
			}
			bg := context.WithoutCancel(ctx)
			t, err := d.Tasks.Create(bg, tasks.CreateInput{TenantID: c.TenantID, UserID: c.UserID, AgentID: c.AgentID, Name: p.Name, Prompt: p.Instruction, Cron: p.Cron, Target: target})
			if err != nil {
				act.Finish(bg, actions.StatusFailed, err.Error())
				return agent.Result{}, err
			}
			nextRun := when(tasks.NextRun(t))
			act.Finish(bg, actions.StatusDone, "已创建，下次运行："+nextRun)
			return agent.Text(fmt.Sprintf("已创建定时任务「%s」，%s运行，下次：%s。", p.Name, tasks.DescribeCron(p.Cron), nextRun), map[string]any{"taskId": t.ID})
		}),
	}
}

func listScheduledTasks(c *Context, d *Deps) *agent.Tool {
	return &agent.Tool{
		Name:        "list_scheduled_tasks",
		Description: "List the current user's scheduled tasks.",
		Parameters:  agent.ObjectSchema(agent.Schema{}),
		Execute: run(func(ctx context.Context, _ struct{}) (agent.Result, error) {
			if c.UserID == "" {
				return agent.Result{}, errors.New("需要登录")
			}
			list, err := d.Tasks.List(ctx, c.UserID)
			if err != nil {
				return agent.Result{}, err
			}
			if len(list) == 0 {
				return agent.Text("用户还没有定时任务。", map[string]any{"count": 0})
			}
			lines := make([]string, len(list))
			for i, t := range list {
				state := "已暂停"
				if t.Enabled {
					state = "下次 " + when(tasks.NextRun(t))
				}
				line := fmt.Sprintf("- %s：%s，发到%s，%s", t.Name, tasks.DescribeCron(t.Cron), t.Target.Describe(), state)
				if t.LastRunAt != nil {
					line += "，上次 " + when(t.LastRunAt)
					if t.LastStatus != nil && *t.LastStatus == "failed" {
						line += "（失败）"
					}
				}
				lines[i] = line
			}
			return agent.Text(strings.Join(lines, "\n"), map[string]any{"count": len(list)})
		}),
	}
}

func manageScheduledTask(c *Context, d *Deps) *agent.Tool {
	return &agent.Tool{
		Name:        "manage_scheduled_task",
		Description: "Pause, resume, delete, or run now one of the current user's scheduled tasks. Only when the user asks.",
		Parameters: agent.ObjectSchema(agent.Schema{
			"name":   agent.StringProp("Task name (or part of it)"),
			"action": agent.EnumProp("", "pause", "resume", "delete", "run_now"),
		}, "name", "action"),
		Execute: run(func(ctx context.Context, p struct {
			Name   string `json:"name"`
			Action string `json:"action"`
		},
		) (agent.Result, error) {
			if c.UserID == "" {
				return agent.Result{}, errors.New("需要登录")
			}
			list, err := d.Tasks.List(ctx, c.UserID)
			if err != nil {
				return agent.Result{}, err
			}
			var exact, partial []*tasks.Task
			for _, t := range list {
				if t.Name == p.Name {
					exact = append(exact, t)
				} else if strings.Contains(t.Name, p.Name) {
					partial = append(partial, t)
				}
			}
			hits := exact
			if len(hits) == 0 {
				hits = partial
			}
			if len(hits) == 0 {
				return agent.Result{}, fmt.Errorf("没有叫「%s」的定时任务", p.Name)
			}
			if len(hits) > 1 {
				names := make([]string, len(hits))
				for i, h := range hits {
					names[i] = "「" + h.Name + "」"
				}
				return agent.Result{}, fmt.Errorf("有多个任务匹配：%s，请说明是哪一个", strings.Join(names, "、"))
			}
			t := hits[0]
			var done string
			switch p.Action {
			case "pause":
				err, done = d.Tasks.SetEnabled(ctx, t, false), "已暂停"
			case "resume":
				err, done = d.Tasks.SetEnabled(ctx, t, true), "已恢复"
			case "delete":
				err, done = d.Tasks.Remove(ctx, t), "已删除"
			case "run_now":
				err, done = d.Tasks.RunNow(ctx, t), "已开始运行，结果稍后发到飞书"
			default:
				return agent.Result{}, fmt.Errorf("不支持的操作：%s", p.Action)
			}
			if err != nil {
				return agent.Result{}, err
			}
			return agent.Text("「"+t.Name+"」"+done+"。", map[string]any{"taskId": t.ID, "action": p.Action})
		}),
	}
}
