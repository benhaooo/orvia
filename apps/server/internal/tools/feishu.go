package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"orvia/internal/agent"
	"orvia/internal/feishu"
	"orvia/internal/platform/clock"
	"orvia/internal/platform/tokens"
	"orvia/internal/platform/tooldesc"
)

var shanghai = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

var weekdays = []string{"日", "一", "二", "三", "四", "五", "六"}

func currentTime(_ *Context, _ *Deps) *agent.Tool {
	return &agent.Tool{
		Description: "Get the current date and time. Use it for questions about today, this week, deadlines, etc.",
		Parameters:  agent.ObjectSchema(agent.Schema{"timeZone": agent.StringProp("IANA time zone, default Asia/Shanghai")}),
		Execute: run(func(_ context.Context, p struct {
			TimeZone string `json:"timeZone"`
		},
		) (agent.Result, error) {
			tz := p.TimeZone
			if tz == "" {
				tz = "Asia/Shanghai"
			}
			loc, err := time.LoadLocation(tz)
			if err != nil {
				return agent.Result{}, fmt.Errorf("未知的时区：%s", tz)
			}
			now := clock.Now().In(loc)
			text := fmt.Sprintf("%d年%d月%d日星期%s %02d:%02d（%s）", now.Year(), int(now.Month()), now.Day(), weekdays[now.Weekday()], now.Hour(), now.Minute(), tz)
			return agent.Text(text, map[string]any{"iso": now.UTC().Format("2006-01-02T15:04:05.000Z"), "timeZone": tz})
		}),
	}
}

// asUser 用员工本人的身份执行 fn。
func asUser[T any](ctx context.Context, c *Context, d *Deps, fn func(token string) (T, error)) (T, error) {
	var out T
	if c.FeishuOpenID == "" || c.UserID == "" {
		return out, noFeishu(c, d)
	}
	err := d.Auth.AsUser(ctx, c.UserID, func(token string) (err error) {
		out, err = fn(token)
		return err
	})
	if errors.Is(err, tokens.ErrUnauthorized) {
		missing := &agent.UnauthorizedError{Target: feishu.AuthTarget, System: feishuName}
		if errors.Is(err, feishu.ErrScopeMissing) {
			missing.Hint = "如果授权之后还是不行，请管理员到飞书开放平台开通这项权限。"
		}
		return out, missing
	}
	return out, err
}

// noFeishu 区分飞书工具不可用的具体原因（企业未接入飞书、非飞书会话或当前用户未关联飞书账号），便于给出准确引导。
func noFeishu(c *Context, d *Deps) error {
	switch {
	case !feishuReady(d):
		return errors.New("企业没有接入飞书，这个工具用不了")
	case c.UserID == "":
		return errors.New("这个工具只能在飞书对话里用")
	default:
		return fmt.Errorf("用户还没有关联飞书账号，这个工具用不了。请告诉用户：到个人页面 %s 关联飞书后再问一次。不要编造结果。", d.Auth.ProfileURL())
	}
}

func client(c *Context, d *Deps) (*feishu.Client, error) {
	if c.FeishuOpenID == "" {
		return nil, noFeishu(c, d)
	}
	return d.Feishu.Client()
}

const maxDocChars = 30_000

var tags = regexp.MustCompile(`</?[^>]+>`)

func stripTags(s string) string { return tags.ReplaceAllString(s, "") }

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// flexInt 兼容飞书接口中可能以 JSON 数字或字符串形式返回的整数时间戳。
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	*f = flexInt(n)
	return err
}

// searchSummary 例如：「报销」 · 我创建的 · 最近编辑。
func searchSummary(args map[string]any) string {
	var parts []string
	if q := tooldesc.Text(args["query"]); q != "" {
		parts = append(parts, "「"+q+"」")
	}
	if args["mine"] == true {
		parts = append(parts, "我创建的")
	}
	switch args["sort"] {
	case "recently_edited":
		parts = append(parts, "最近编辑")
	case "recently_opened":
		parts = append(parts, "最近打开")
	}
	return strings.Join(parts, " · ")
}

func searchDocs(c *Context, d *Deps) *agent.Tool {
	sortTypes := map[string]string{"relevance": "DEFAULT_TYPE", "recently_edited": "EDIT_TIME", "recently_opened": "OPEN_TIME"}
	return &agent.Tool{
		Description: "Search Feishu docs and wiki pages the current user can access, using the user's own permissions. Returns titles, links and snippets; use read_doc to read one. " +
			"Can also list documents without a keyword, e.g. the user's own (mine) or recently edited/opened ones.",
		Parameters: agent.ObjectSchema(agent.Schema{
			"query": agent.StringProp("Keywords, in the language the documents are likely written in. Empty = no keyword (use with mine/sort to list documents)"),
			"mine":  agent.Schema{"type": "boolean", "description": "Only documents the current user created"},
			"sort":  agent.EnumProp("Default relevance", "relevance", "recently_edited", "recently_opened"),
			"limit": agent.Schema{"type": "integer", "minimum": 1, "maximum": 20, "description": "Max results, default 8"},
		}),
		Execute: run(func(ctx context.Context, p struct {
			Query string `json:"query"`
			Mine  bool   `json:"mine"`
			Sort  string `json:"sort"`
			Limit int    `json:"limit"`
		},
		) (agent.Result, error) {
			cl, err := client(c, d)
			if err != nil {
				return agent.Result{}, err
			}
			limit := p.Limit
			if limit <= 0 {
				limit = 8
			}
			filter := map[string]any{}
			if p.Mine {
				filter["creator_ids"] = []string{c.FeishuOpenID}
			}
			if st := sortTypes[p.Sort]; p.Sort != "" && p.Sort != "relevance" && st != "" {
				filter["sort_type"] = st
			}
			type unit struct {
				TitleHighlighted   string `json:"title_highlighted"`
				SummaryHighlighted string `json:"summary_highlighted"`
				ResultMeta         struct {
					DocTypes   string  `json:"doc_types"`
					OwnerName  string  `json:"owner_name"`
					UpdateTime flexInt `json:"update_time"`
					URL        string  `json:"url"`
				} `json:"result_meta"`
			}
			var res struct {
				Data struct {
					ResUnits []unit `json:"res_units"`
					Total    int    `json:"total"`
				} `json:"data"`
			}
			_, err = asUser(ctx, c, d, func(token string) (struct{}, error) {
				return struct{}{}, cl.Do(ctx, feishu.Call{
					Method: http.MethodPost, Path: "/open-apis/search/v2/doc_wiki/search", UserToken: token,
					Body: map[string]any{"query": p.Query, "page_size": limit, "doc_filter": filter, "wiki_filter": filter},
				}, &res)
			})
			if err != nil {
				return agent.Result{}, err
			}
			units := res.Data.ResUnits
			if len(units) == 0 {
				what := "符合条件的文档"
				if p.Query != "" {
					what = "和「" + p.Query + "」相关的文档"
				}
				return agent.Text("没有找到"+what+"。", map[string]any{"count": 0})
			}
			lines := make([]string, len(units))
			for i, u := range units {
				m := u.ResultMeta
				var meta []string
				if m.DocTypes != "" {
					meta = append(meta, m.DocTypes)
				}
				if m.OwnerName != "" {
					meta = append(meta, "所有者 "+m.OwnerName)
				}
				if m.UpdateTime > 0 {
					t := time.Unix(int64(m.UpdateTime), 0).In(shanghai)
					meta = append(meta, fmt.Sprintf("更新于 %d/%d/%d", t.Year(), int(t.Month()), t.Day()))
				}
				title := stripTags(u.TitleHighlighted)
				if title == "" {
					title = "（无标题）"
				}
				line := fmt.Sprintf("%d. %s（%s）\n   %s", i+1, title, strings.Join(meta, "，"), m.URL)
				if s := cut(stripTags(u.SummaryHighlighted), 200); s != "" {
					line += "\n   " + s
				}
				lines[i] = line
			}
			return agent.Text(strings.Join(lines, "\n"), map[string]any{"count": len(units), "total": res.Data.Total})
		}),
	}
}

var docURL = regexp.MustCompile(`/(docx|wiki|docs|sheets|base|file|mindnotes|slides)/([A-Za-z0-9]+)`)

func readDoc(c *Context, d *Deps) *agent.Tool {
	return &agent.Tool{
		Description: "Read the text of a Feishu document (docx) or wiki page, with the current user's permissions.",
		Parameters:  agent.ObjectSchema(agent.Schema{"url": agent.StringProp("Link to the Feishu doc or wiki page (as returned by search_docs or pasted by the user)")}, "url"),
		Execute: run(func(ctx context.Context, p struct {
			URL string `json:"url"`
		},
		) (agent.Result, error) {
			m := docURL.FindStringSubmatch(p.URL)
			if m == nil {
				return agent.Result{}, errors.New("看不懂这个链接，需要飞书文档或知识库页面的链接")
			}
			kind, token := m[1], m[2]
			cl, err := client(c, d)
			if err != nil {
				return agent.Result{}, err
			}
			return asUser(ctx, c, d, func(ut string) (agent.Result, error) {
				if kind == "wiki" {
					var node struct {
						Data struct {
							Node struct {
								ObjType  string `json:"obj_type"`
								ObjToken string `json:"obj_token"`
							} `json:"node"`
						} `json:"data"`
					}
					if err := cl.Do(ctx, feishu.Call{
						Method: http.MethodGet, Path: "/open-apis/wiki/v2/spaces/get_node", UserToken: ut,
						Query: url.Values{"token": {token}, "obj_type": {"wiki"}},
					}, &node); err != nil {
						return agent.Result{}, err
					}
					kind, token = node.Data.Node.ObjType, node.Data.Node.ObjToken
				}
				if kind != "docx" {
					what := "「" + kind + "」类型的文件"
					switch kind {
					case "sheet", "sheets":
						what = "电子表格"
					case "bitable", "base":
						what = "多维表格"
					}
					return agent.Result{}, fmt.Errorf("这是%s，暂时只能读取新版文档（docx）的正文", what)
				}
				var raw struct {
					Data struct {
						Content string `json:"content"`
					} `json:"data"`
				}
				if err := cl.Do(ctx, feishu.Call{
					Method: http.MethodGet, Path: "/open-apis/docx/v1/documents/" + url.PathEscape(token) + "/raw_content", UserToken: ut,
					Query: url.Values{"lang": {"0"}},
				}, &raw); err != nil {
					return agent.Result{}, err
				}
				text := raw.Data.Content
				n := len([]rune(text))
				truncated := n > maxDocChars
				if truncated {
					text = cut(text, maxDocChars) + "\n\n……（文档太长，只读取了前面一部分）"
				}
				if text == "" {
					text = "（文档是空的）"
				}
				return agent.Text(text, map[string]any{"documentId": token, "chars": n, "truncated": truncated})
			})
		}),
	}
}

func sendMessageSummary(args map[string]any) string {
	to := "「" + tooldesc.Text(args["name"]) + "」"
	if args["to"] == "group" {
		return "群" + to
	}
	return to
}

func sendMessage(c *Context, d *Deps) *agent.Tool {
	return &agent.Tool{
		Description: "Send a Feishu message, as the bot, to a group the bot is in or to a person. The user is shown the exact message and must confirm before it is sent. " +
			"Only use it when the user asked for a message to be sent.",
		Parameters: agent.ObjectSchema(agent.Schema{
			"to":   agent.EnumProp("Send to a group chat or to one person", "group", "person"),
			"name": agent.StringProp("Group name, or the person's name"),
			"text": agent.StringProp("Message text, written in full (the user will see it before it is sent)"),
		}, "to", "name", "text"),
		Prepare: run(func(ctx context.Context, p struct {
			To   string `json:"to"`
			Name string `json:"name"`
			Text string `json:"text"`
		},
		) (*agent.Proposal, error) {
			if c.UserID == "" {
				return nil, noFeishu(c, d)
			}
			cl, err := client(c, d)
			if err != nil {
				return nil, err
			}
			var toType, toID, label string
			if p.To == "group" {
				var res feishu.Paged[struct {
					ChatID string `json:"chat_id"`
					Name   string `json:"name"`
				}]
				if err := cl.Do(ctx, feishu.Call{Method: http.MethodGet, Path: "/open-apis/im/v1/chats", Query: url.Values{"page_size": {"100"}}}, &res); err != nil {
					return nil, err
				}
				var exact, partial []struct{ id, name string }
				for _, ch := range res.Data.Items {
					if ch.ChatID == "" || ch.Name == "" {
						continue
					}
					if ch.Name == p.Name {
						exact = append(exact, struct{ id, name string }{ch.ChatID, ch.Name})
					} else if strings.Contains(ch.Name, p.Name) {
						partial = append(partial, struct{ id, name string }{ch.ChatID, ch.Name})
					}
				}
				hits := exact
				if len(hits) == 0 {
					hits = partial
				}
				if len(hits) == 0 {
					return nil, fmt.Errorf("机器人不在名字包含「%s」的群里。需要先把机器人拉进那个群。", p.Name)
				}
				if len(hits) > 1 {
					names := make([]string, len(hits))
					for i, h := range hits {
						names[i] = "「" + h.name + "」"
					}
					return nil, fmt.Errorf("有多个群匹配「%s」：%s。请让用户说清楚是哪一个。", p.Name, strings.Join(names, "、"))
				}
				toType, toID, label = "chat_id", hits[0].id, "群「"+hits[0].name+"」"
			} else {
				type person struct {
					OpenID string `json:"open_id"`
					Name   string `json:"name"`
				}
				people, err := asUser(ctx, c, d, func(ut string) ([]person, error) {
					var res struct {
						Data struct {
							Users []person `json:"users"`
						} `json:"data"`
					}
					err := cl.Do(ctx, feishu.Call{
						Method: http.MethodGet, Path: "/open-apis/search/v1/user", UserToken: ut,
						Query: url.Values{"query": {p.Name}, "page_size": {"10"}},
					}, &res)
					return res.Data.Users, err
				})
				if err != nil {
					return nil, err
				}
				var hits []person
				for _, u := range people {
					if u.Name == p.Name {
						hits = append(hits, u)
					}
				}
				if len(hits) == 0 {
					hits = people
				}
				if len(hits) == 0 {
					return nil, fmt.Errorf("企业通讯录里没找到「%s」。机器人只能给本企业的同事发消息，外部联系人和飞书好友发不了；也可能是名字写得不完全一样。", p.Name)
				}
				if len(hits) > 1 {
					names := make([]string, len(hits))
					for i, h := range hits {
						names[i] = h.Name
					}
					return nil, fmt.Errorf("找到多个人：%s。请让用户说清楚是哪一个。", strings.Join(names, "、"))
				}
				toType, toID, label = "open_id", hits[0].OpenID, hits[0].Name
			}

			text := p.Text + "\n\n—— " + c.UserName + " 通过机器人发送"
			return &agent.Proposal{
				Title: "发送消息", Body: "**发给**：" + label + "\n\n**内容**：\n" + quote(text),
				Run: func(ctx context.Context) (agent.Result, string, error) {
					// 发出去就收不回来，发到一半不随停止取消。
					messageID, err := d.Feishu.SendText(context.WithoutCancel(ctx), toType, toID, text)
					if err != nil {
						why := err.Error()
						if feishu.Code(err) == 230002 {
							why = "机器人不在这个群里"
						}
						return agent.Result{}, why, fmt.Errorf("发送失败：%s", why)
					}
					return agent.Result{Text: "已发送给" + label + "。", Details: map[string]any{"messageId": messageID}}, "已发给" + label, nil
				},
			}, nil
		}),
	}
}

func quote(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	return strings.Join(lines, "\n")
}

func feishuReady(d *Deps) bool {
	_, err := d.Feishu.Current()
	return err == nil
}
