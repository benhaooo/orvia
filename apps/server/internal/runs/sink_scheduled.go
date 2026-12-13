package runs

import (
	"context"
	"log/slog"
	"strings"

	"orvia/internal/feishu"
	"orvia/internal/tasks"
)

type ScheduledSink struct {
	*WebSink
	Feishu      *feishu.Service
	Name        string
	Target      tasks.Target
	OwnerOpenID string
	OwnerName   string
	OnDone      func(ctx context.Context, ok bool)
}

func (s *ScheduledSink) Finish(ctx context.Context, end End) {
	ok := end.Error == "" && !end.Aborted && strings.TrimSpace(end.Text) != ""
	why := end.Error
	if why == "" {
		why = "没有得到结果"
		if end.Aborted {
			why = "已停止"
		}
	}
	t := s.Target
	deliveryFailed := false
	if ok {
		footer := "可以在网页的「定时任务」里暂停或删除"
		toType := "open_id"
		if t.Type == "feishu_chat" {
			footer = "由 " + s.OwnerName + " 创建的定时任务 · 以 " + s.OwnerName + " 的权限运行"
			toType = "chat_id"
		}
		where := "飞书"
		if t.Type == "feishu_chat" {
			where = "群「" + t.Label + "」"
		}
		if _, err := s.Feishu.Send(ctx, t.AppID, toType, t.ID, "interactive", feishu.TaskResultCard(s.Name, end.Text, footer, false)); err != nil {
			ok, deliveryFailed = false, true
			why = "结果没能发到" + where
			slog.Warn("deliver task result", "task", s.Name, "err", err)
		}
		for _, f := range end.Files {
			if !ok {
				break
			}
			if err := s.Feishu.SendFile(ctx, t.AppID, toType, t.ID, f.Name, f.Data); err != nil {
				ok, deliveryFailed = false, true
				why = "文件「" + f.Name + "」没能发到" + where
				slog.Warn("deliver task file", "task", s.Name, "err", err)
			}
		}
	}
	// 失败通知仅发给创建者本人，不发往群聊；若本来就是单聊投递给本人时失败，也不再重复通知。
	if !ok && !end.Aborted && s.OwnerOpenID != "" && (t.Type != "feishu_user" || t.ID != s.OwnerOpenID || !deliveryFailed) {
		if _, err := s.Feishu.Send(ctx, t.AppID, "open_id", s.OwnerOpenID, "interactive",
			feishu.TaskResultCard(s.Name, why, "可以在网页的「定时任务」里查看运行记录", true)); err != nil {
			slog.Warn("notify task owner", "task", s.Name, "err", err)
		}
	}
	s.OnDone(ctx, ok)
}
