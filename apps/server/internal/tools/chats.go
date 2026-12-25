package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"orvia/internal/agent"
	"orvia/internal/chat"
	"orvia/internal/feishu"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tooldesc"
)

// 使用员工本人令牌实时读取其所在群聊记录，不在本地数据库落盘；
// 在群聊场景下限制只能读取当前所在群，防止其他会话内容泄露到多人共享群里。

const (
	maxMessages  = 200
	maxChatChars = 30_000
)

type groupChat struct {
	ChatID      string `json:"chat_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	External    bool   `json:"external"`
}

type chatMessage struct {
	MessageID  string `json:"message_id"`
	MsgType    string `json:"msg_type"`
	CreateTime string `json:"create_time"`
	Deleted    bool   `json:"deleted"`
	Sender     *struct {
		ID         string `json:"id"`
		SenderType string `json:"sender_type"`
	} `json:"sender"`
	Body *struct {
		Content string `json:"content"`
	} `json:"body"`
	Mentions []struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	} `json:"mentions"`
}

func myChats(ctx context.Context, cl *feishu.Client, token string) ([]groupChat, error) {
	return feishu.ListAll[groupChat](ctx, cl, feishu.Call{Method: http.MethodGet, Path: "/open-apis/im/v1/chats", UserToken: token, Query: url.Values{"page_size": {"100"}}}, 500)
}

func listMyChats(c *Context, d *Deps) *agent.Tool {
	return &agent.Tool{
		Description: "List the Feishu group chats the current user is a member of (with the user's own permissions). Use it to find a chat before read_chat.",
		Parameters:  agent.ObjectSchema(agent.Schema{"query": agent.StringProp("Part of the group name to filter by")}),
		Execute: run(func(ctx context.Context, p struct {
			Query string `json:"query"`
		},
		) (agent.Result, error) {
			cl, err := client(c, d)
			if err != nil {
				return agent.Result{}, err
			}
			chats, err := asUser(ctx, c, d, func(t string) ([]groupChat, error) { return myChats(ctx, cl, t) })
			if err != nil {
				return agent.Result{}, err
			}
			var hits []groupChat
			for _, ch := range chats {
				if p.Query == "" || strings.Contains(ch.Name, p.Query) {
					hits = append(hits, ch)
				}
			}
			if len(hits) == 0 {
				msg := "用户不在任何群里。"
				if p.Query != "" {
					msg = "没有名字包含「" + p.Query + "」的群。"
				}
				return agent.Text(msg, map[string]any{"count": 0})
			}
			var lines []string
			for _, ch := range hits[:min(len(hits), 100)] {
				name := ch.Name
				if name == "" {
					name = "（未命名群）"
				}
				line := "- " + name
				if ch.External {
					line += "（外部群）"
				}
				if ch.Description != "" {
					line += "：" + cut(ch.Description, 60)
				}
				lines = append(lines, line)
			}
			return agent.Text(fmt.Sprintf("共 %d 个群：\n%s", len(hits), strings.Join(lines, "\n")), map[string]any{"count": len(hits)})
		}),
	}
}

// readChatSummary 例如：「项目群」 · yesterday，或：当前会话 · 24 小时。
func readChatSummary(args map[string]any) string {
	var parts []string
	switch name := tooldesc.Text(args["chat"]); name {
	case "":
	case "current":
		parts = append(parts, "当前会话")
	default:
		parts = append(parts, "「"+name+"」")
	}
	if date := tooldesc.Text(args["date"]); date != "" {
		parts = append(parts, date)
	}
	if hours := tooldesc.Text(args["hours"]); hours != "" {
		parts = append(parts, hours+" 小时")
	}
	return strings.Join(parts, " · ")
}

func readChat(c *Context, d *Deps) *agent.Tool {
	return &agent.Tool{
		Description: `Read recent messages of a Feishu chat the current user is in, with the user's own permissions: who said what, when. Use "current" for this conversation. ` +
			"In a group conversation only the current group can be read.",
		Parameters: agent.ObjectSchema(agent.Schema{
			"chat":  agent.StringProp(`Group name (as in list_my_chats), or "current" for the conversation you are in`),
			"hours": agent.Schema{"type": "number", "minimum": 1, "maximum": 24 * 30, "description": "How far back to read, in hours. Default 24. Ignored when date is given"},
			"date":  agent.StringProp(`Read one calendar day (China time) instead: "today", "yesterday", or YYYY-MM-DD. Use it for 昨天/前一天/某天`),
			"limit": agent.Schema{"type": "integer", "minimum": 1, "maximum": maxMessages, "description": fmt.Sprintf("Max messages, newest first, default 80, max %d", maxMessages)},
		}, "chat"),
		Execute: run(func(ctx context.Context, p struct {
			Chat  string  `json:"chat"`
			Hours float64 `json:"hours"`
			Date  string  `json:"date"`
			Limit int     `json:"limit"`
		},
		) (agent.Result, error) {
			if c.FeishuOpenID == "" {
				return agent.Result{}, noFeishu(c, d)
			}
			cl, err := client(c, d)
			if err != nil {
				return agent.Result{}, err
			}
			wantsCurrent := p.Chat == "current" || p.Chat == "当前"
			return asUser(ctx, c, d, func(token string) (agent.Result, error) {
				var chatID, chatName string
				if wantsCurrent {
					if c.FeishuChatID == "" {
						return agent.Result{}, errors.New("当前不是飞书会话，请说明要读哪个群")
					}
					chatID, chatName = c.FeishuChatID, "当前群聊"
					if c.Kind == chat.KindFeishuP2P {
						chatName = "和机器人的单聊"
					}
				} else {
					chats, err := myChats(ctx, cl, token)
					if err != nil {
						return agent.Result{}, err
					}
					var exact, partial []groupChat
					for _, ch := range chats {
						if ch.Name == p.Chat {
							exact = append(exact, ch)
						} else if strings.Contains(ch.Name, p.Chat) {
							partial = append(partial, ch)
						}
					}
					hits := exact
					if len(hits) == 0 {
						hits = partial
					}
					if len(hits) == 0 {
						return agent.Result{}, fmt.Errorf("用户所在的群里没有叫「%s」的。单聊记录暂时读不了，只能读群聊。", p.Chat)
					}
					if len(hits) > 1 {
						names := make([]string, len(hits))
						for i, h := range hits {
							names[i] = "「" + h.Name + "」"
						}
						return agent.Result{}, fmt.Errorf("有多个群匹配「%s」：%s。请让用户说清楚是哪一个。", p.Chat, strings.Join(names, "、"))
					}
					chatID, chatName = hits[0].ChatID, "群「"+hits[0].Name+"」"
				}
				// 群聊属于多人共享上下文，禁止读取其他会话内容以免造成隐私泄露。
				if c.Kind == chat.KindFeishuGroup && chatID != c.FeishuChatID {
					return agent.Result{}, errors.New("在群里只能读当前这个群的聊天记录。要看其他会话，请让用户私聊机器人或在网页里问。")
				}

				limit := p.Limit
				if limit <= 0 {
					limit = 80
				}
				limit = min(limit, maxMessages)
				hours := p.Hours
				if hours <= 0 {
					hours = 24
				}
				q := url.Values{"container_id_type": {"chat"}, "container_id": {chatID}, "sort_type": {"ByCreateTimeDesc"}, "page_size": {"50"}}
				period := fmt.Sprintf("最近 %s 小时", strconv.FormatFloat(hours, 'f', -1, 64))
				if p.Date != "" {
					start, end, label, err := dayRange(p.Date)
					if err != nil {
						return agent.Result{}, err
					}
					q.Set("start_time", strconv.FormatInt(start, 10))
					q.Set("end_time", strconv.FormatInt(end, 10))
					period = label
				} else {
					q.Set("start_time", strconv.FormatInt(time.Now().Unix()-int64(hours*3600+0.5), 10))
				}
				msgs, err := feishu.ListAll[chatMessage](ctx, cl, feishu.Call{Method: http.MethodGet, Path: "/open-apis/im/v1/messages", UserToken: token, Query: q}, limit)
				if err != nil {
					return agent.Result{}, err
				}

				// 过滤系统通知类消息（如入群、改群名），避免干扰对话摘要。
				var shown []chatMessage
				for _, m := range msgs {
					if !m.Deleted && m.MsgType != "system" {
						shown = append(shown, m)
					}
				}
				if len(shown) > limit {
					shown = shown[:limit]
				}
				slices.Reverse(shown)
				if len(shown) == 0 {
					return agent.Text(chatName+period+"没有消息。", map[string]any{"count": 0})
				}

				names := senderNames(ctx, d, cl, token, shown)
				lines := make([]string, len(shown))
				for i, m := range shown {
					name := "未知"
					if m.Sender != nil {
						if n, ok := names[m.Sender.ID]; ok {
							name = n
						}
					}
					lines[i] = fmt.Sprintf("[%s] %s：%s", msgTime(m.CreateTime), name, render(m))
				}
				text := strings.Join(lines, "\n")
				if r := []rune(text); len(r) > maxChatChars {
					text = "……（更早的消息已省略）\n" + string(r[len(r)-maxChatChars:])
				}
				more := ""
				if len(shown) >= limit {
					more = "（只取了最新的这些）"
				}
				return agent.Text(fmt.Sprintf("%s，%s共 %d 条消息%s：\n%s", chatName, period, len(shown), more, text),
					map[string]any{"chatId": chatID, "count": len(shown), "period": period})
			})
		}),
	}
}

func senderNames(ctx context.Context, d *Deps, cl *feishu.Client, token string, msgs []chatMessage) map[string]string {
	names := map[string]string{}
	var ids []string
	seen := map[string]bool{}
	for _, m := range msgs {
		if m.Sender == nil {
			continue
		}
		if m.Sender.SenderType != "user" {
			names[m.Sender.ID] = "机器人"
		} else if !seen[m.Sender.ID] {
			seen[m.Sender.ID] = true
			ids = append(ids, m.Sender.ID)
		}
	}
	if len(ids) > 0 {
		known, _ := query.New(d.Pool).KnownNames(ctx, query.KnownNamesParams{OpenIds: ids, UnknownName: feishu.UnknownName})
		for _, k := range known {
			names[k.OpenID] = k.Name
		}
	}
	var unknown []string
	for _, id := range ids {
		if _, ok := names[id]; !ok {
			unknown = append(unknown, id)
		}
	}
	for i := 0; i < len(unknown); i += 50 {
		batch := unknown[i:min(i+50, len(unknown))]
		var res struct {
			Data struct {
				Items []struct {
					OpenID string `json:"open_id"`
					Name   string `json:"name"`
				} `json:"items"`
			} `json:"data"`
		}
		if err := cl.Do(ctx, feishu.Call{
			Method: http.MethodGet, Path: "/open-apis/contact/v3/users/batch", UserToken: token,
			Query: url.Values{"user_ids": batch, "user_id_type": {"open_id"}},
		}, &res); err != nil {
			break // 缺少通讯录权限时跳过查询，后续退化为显示成员 ID 尾号
		}
		for _, u := range res.Data.Items {
			if u.Name != "" {
				names[u.OpenID] = u.Name
			}
		}
	}
	for _, id := range unknown {
		if _, ok := names[id]; !ok {
			r := []rune(id)
			names[id] = "成员" + string(r[max(0, len(r)-4):])
		}
	}
	return names
}

var spaces = regexp.MustCompile(`\s+`)

func render(m chatMessage) string {
	body := map[string]any{}
	if m.Body != nil {
		_ = json.Unmarshal([]byte(m.Body.Content), &body)
	}
	var text string
	switch m.MsgType {
	case "text":
		text, _ = body["text"].(string)
	case "post":
		text = feishu.PostText(body)
	case "image":
		return "[图片]"
	case "file":
		if n, _ := body["file_name"].(string); n != "" {
			return "[文件：" + n + "]"
		}
		return "[文件]"
	case "audio":
		return "[语音]"
	case "media":
		return "[视频]"
	case "sticker":
		return "[表情]"
	case "interactive":
		// 互动卡片（含机器人自身回复）结构为标题加嵌套元素，递归提取其中的纯文本。
		var parts []string
		if t, _ := body["title"].(string); strings.TrimSpace(t) != "" {
			parts = append(parts, t)
		}
		parts = append(parts, cardTexts(body["elements"])...)
		var uniq []string
		seen := map[string]bool{}
		for _, p := range parts {
			if strings.TrimSpace(p) != "" && !seen[p] {
				seen[p] = true
				uniq = append(uniq, p)
			}
		}
		if len(uniq) == 0 {
			return "[卡片消息]"
		}
		return "[卡片] " + cut(strings.TrimSpace(spaces.ReplaceAllString(strings.Join(uniq, " "), " ")), 800)
	case "share_chat":
		return "[分享群名片]"
	case "share_user":
		return "[分享个人名片]"
	case "merge_forward":
		return "[合并转发的聊天记录]"
	case "system":
		return "[系统消息]"
	default:
		return "[" + m.MsgType + "]"
	}
	for _, x := range m.Mentions {
		if x.Key != "" {
			text = strings.ReplaceAll(text, x.Key, "@"+x.Name)
		}
	}
	return cut(strings.TrimSpace(spaces.ReplaceAllString(text, " ")), 2000)
}

func cardTexts(node any) []string {
	switch n := node.(type) {
	case []any:
		var out []string
		for _, x := range n {
			out = append(out, cardTexts(x)...)
		}
		return out
	case map[string]any:
		if n["tag"] == "img" || n["tag"] == "button" {
			return nil
		}
		var out []string
		if s, ok := n["text"].(string); ok {
			out = append(out, s)
		} else if s, ok := n["content"].(string); ok {
			out = append(out, s)
		}
		keys := make([]string, 0, len(n))
		for k := range n {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			v := n[k]
			if _, isStr := v.(string); isStr && (k == "text" || k == "content") {
				continue
			}
			out = append(out, cardTexts(v)...)
		}
		return out
	}
	return nil
}

var ymd = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func dayRange(date string) (start, end int64, label string, err error) {
	now := time.Now().In(shanghai)
	today := now.Format("2006-01-02")
	day := strings.TrimSpace(date)
	switch day {
	case "today", "今天":
		day = today
	case "yesterday", "昨天":
		day = now.AddDate(0, 0, -1).Format("2006-01-02")
	}
	if !ymd.MatchString(day) {
		return 0, 0, "", fmt.Errorf("日期格式不对：%s，请用 today、yesterday 或 YYYY-MM-DD", date)
	}
	t, perr := time.ParseInLocation("2006-01-02", day, shanghai)
	if perr != nil {
		return 0, 0, "", fmt.Errorf("日期格式不对：%s，请用 today、yesterday 或 YYYY-MM-DD", date)
	}
	label = fmt.Sprintf("%d月%d日", int(t.Month()), t.Day())
	if day == today {
		label += "（今天）"
	}
	return t.Unix(), t.Unix() + 86_400 - 1, label, nil
}

func msgTime(ms string) string {
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return ms
	}
	t := time.UnixMilli(n).In(shanghai)
	return fmt.Sprintf("%02d/%02d %02d:%02d", int(t.Month()), t.Day(), t.Hour(), t.Minute())
}
