package atlas

import (
	"context"
	"slices"

	"orvia/internal/agent"
	"orvia/internal/chat"
	"orvia/internal/connectors"
	"orvia/internal/platform/db/query"
	"orvia/internal/sandbox"
	"orvia/internal/tools"
)

type Entry struct {
	ID    chat.Kind `json:"id"`
	Label string    `json:"label"`
	Icon  string    `json:"icon"`
}

var Entries = []Entry{
	{chat.KindFeishuP2P, "飞书私聊", "message"},
	{chat.KindFeishuGroup, "飞书群聊", "users"},
	{chat.KindWeb, "网页", "monitor"},
	{chat.KindScheduled, "定时任务", "clock"},
}

// Resource 是智能体能用到的一处资源：一组工具，或「联网搜索」「电脑」。
type Resource struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// 取值见前端 atlas/NodeView.tsx。
	Icon     string `json:"icon"`
	Identity string `json:"identity,omitempty"`
	// 有智能体在用。没有时显示为「可接入」。
	Connected bool           `json:"connected"`
	Tools     []ResourceTool `json:"tools"`
	Calls     int32          `json:"calls"`
	Errors    int32          `json:"errors"`
}

type ResourceTool struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// 有智能体勾选了它。
	Enabled bool  `json:"enabled"`
	Calls   int32 `json:"calls"`
	Errors  int32 `json:"errors"`
}

// missing 是 Orvia 还没有的能力，只有这里是手写的清单，其他资源都从工具的定义得出。
var missing = []Resource{
	{ID: "mail", Label: "企业邮箱", Description: "整理收件箱、起草和发送邮件", Icon: "mail", Tools: []ResourceTool{}},
	{ID: "im_more", Label: "钉钉 · 企业微信", Description: "同一个智能体接入更多办公平台", Icon: "plug", Tools: []ResourceTool{}},
}

// business 在一个连接器都没有时显示，提示可以接入公司自己的系统。
var business = Resource{ID: "business", Label: "业务系统", Description: "连接 CRM、ERP、工单等系统，直接查询业务数据", Icon: "database", Tools: []ResourceTool{}}

var identityText = map[string]string{
	connectors.AuthNone:      "无需认证",
	connectors.AuthShared:    "使用公司统一的凭据访问",
	connectors.AuthUserOAuth: "以员工本人的账号访问，看不到他本来看不到的内容",
	connectors.AuthIdentity:  "带上签名的员工身份，由公司系统按员工权限返回",
}

// agentsAndResources 填上智能体和资源。新增工具时这里不用改：资源从工具的定义、连接器和「电脑」的工具得出。
func (s *Service) agentsAndResources(ctx context.Context, p *Picture, stats []query.ToolStatsRow) error {
	agents, err := s.admin.Agents(ctx)
	if err != nil {
		return err
	}
	catalog, err := s.admin.Tools(ctx)
	if err != nil {
		return err
	}
	// 管理员开着的工具，和其中有智能体在用的。
	offered, used := map[string]bool{}, map[string]bool{}
	for _, t := range catalog.General {
		offered[t.Name] = true
	}
	for _, t := range catalog.Feishu {
		offered[t.Name] = catalog.FeishuEnabled && t.Enabled
	}
	for _, g := range catalog.Connectors {
		for _, t := range g.Tools {
			offered[t.Name] = g.Enabled
		}
	}
	computer := sandbox.Tools()
	for _, a := range agents {
		n := 0
		for _, name := range a.Tools {
			if offered[name] {
				used[name] = true
				n++
			}
		}
		if a.WebSearch {
			used[agent.WebSearch.Name] = true
			n++
		}
		if a.ComputerEnabled {
			for _, t := range computer {
				used[t.Name] = true
			}
			n++
		}
		p.Agents = append(p.Agents, map[string]any{"id": a.ID, "name": a.Name, "tools": n})
	}

	stat := map[string]query.ToolStatsRow{}
	for _, st := range stats {
		stat[st.Tool] = st
	}
	use := func(r *Resource, name, label string) {
		st := stat[name]
		r.Tools = append(r.Tools, ResourceTool{Name: name, Label: label, Enabled: used[name], Calls: st.Calls, Errors: st.Errors})
		r.Connected = r.Connected || used[name]
		r.Calls += st.Calls
		r.Errors += st.Errors
	}

	for _, d := range slices.Concat(tools.Feishu, tools.General) {
		if d.Group == (tools.Group{}) {
			continue
		}
		// 同一组的工具在定义里排在一起。
		id := "group:" + d.Group.System + d.Group.Name
		if n := len(p.Resources); n == 0 || p.Resources[n-1].ID != id {
			p.Resources = append(p.Resources, Resource{ID: id, Label: d.Group.System + d.Group.Name, Description: d.Group.Description, Icon: d.Group.Icon})
		}
		use(&p.Resources[len(p.Resources)-1], d.Name, d.FullLabel())
	}
	search := Resource{ID: "web_search", Label: agent.WebSearch.Label, Description: "检索公开网页、新闻和行业资料，回答时附上来源", Icon: "globe"}
	use(&search, agent.WebSearch.Name, agent.WebSearch.Label)
	box := Resource{ID: "computer", Label: "电脑", Description: "临时的计算环境：跑代码分析数据、生成图表，做 PPT、Word、Excel", Icon: "terminal"}
	for _, t := range computer {
		use(&box, t.Name, t.Label)
	}
	p.Resources = append(p.Resources, search, box)
	for _, g := range catalog.Connectors {
		r := Resource{ID: "connector:" + g.ID, Label: g.Name, Description: "公司接入的连接器（MCP）", Icon: "database", Identity: identityText[g.Auth]}
		for _, t := range g.Tools {
			use(&r, t.Name, g.Name+" · "+t.Label)
		}
		p.Resources = append(p.Resources, r)
	}
	if len(catalog.Connectors) == 0 {
		p.Resources = append(p.Resources, business)
	}
	p.Resources = append(p.Resources, missing...)
	return nil
}
