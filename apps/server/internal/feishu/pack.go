package feishu

import (
	"context"
	"slices"

	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tooldesc"
)

// 飞书工具包按连接器方式统一管理（connectors 表中 kind="feishu"、slug=PackSlug，工具项存在 connector_tools），
// 具体执行逻辑位于 internal/tools。各工具所需的员工飞书授权 scope 在此声明，授权范围会随管理员开启的工具动态变化。
const (
	PackKind = "feishu"
	PackSlug = "feishu"
	PackName = "飞书"
)

type PackTool struct {
	Name        string
	Label       string
	Description string
	Scopes      []string
	ReadOnly    bool
	// 执行前会通过独立卡片向员工请求确认，管理员不可关闭该确认步骤。
	Confirms bool
	// 依赖智能体电脑沙箱（需读取沙箱内生成的文件）。
	Computer bool
	Desc     tooldesc.Desc
}

var Pack = []PackTool{
	{
		Name: "search_docs", Label: "搜索文档", Description: "搜索云文档和知识库，可列出「我创建的」「最近编辑的」",
		Scopes: []string{"search:docs:read"}, ReadOnly: true, Desc: tooldesc.Desc{Kind: tooldesc.KindSearch, Summary: "query"},
	},
	{
		Name: "read_doc", Label: "读取文档", Description: "读取新版文档和知识库页面的正文",
		Scopes: []string{"docx:document:readonly", "wiki:wiki:readonly"}, ReadOnly: true, Desc: tooldesc.Desc{Kind: tooldesc.KindRead, Summary: "url"},
	},
	{
		Name: "list_my_chats", Label: "列出我的群聊", Description: "列出员工所在的飞书群",
		Scopes: []string{"im:chat:readonly"}, ReadOnly: true, Desc: tooldesc.Desc{Kind: tooldesc.KindRead},
	},
	{
		Name: "read_chat", Label: "读取聊天记录", Description: "读取员工所在群聊最近的消息；在群里提问时只能读当前这个群",
		Scopes: []string{"im:message:readonly", "contact:user.base:readonly"}, ReadOnly: true, Desc: tooldesc.Desc{Kind: tooldesc.KindRead, Summary: "chat"},
	},
	{
		Name: "send_message", Label: "发送消息", Description: "以机器人的名义给群或某个人发消息，发送前要发起人确认",
		Scopes: []string{"contact:user:search"}, Confirms: true, Desc: tooldesc.Desc{Kind: tooldesc.KindSend, Summary: "name"},
	},
	{
		Name: "save_to_feishu", Label: "存到云空间", Description: "把智能体在电脑上做好的文件存到员工自己的云空间（需要开启「电脑」）",
		Scopes: []string{"drive:file:upload", "drive:drive.metadata:readonly"}, Computer: true, Desc: tooldesc.Desc{Kind: tooldesc.KindWrite, Summary: "paths"},
	},
}

// 无论启用哪些工具都会请求的基础 scope，用于刷新令牌与识别授权员工身份。
var BaseScopes = []string{"offline_access", "auth:user.id:read"}

// 各 scope 的用途说明，供管理员在飞书开放平台开通权限时对照查看。
var ScopeLabels = map[string]string{
	"offline_access":                "保持授权（刷新令牌），员工不用反复授权",
	"auth:user.id:read":             "识别授权的是哪位员工",
	"search:docs:read":              "搜索云文档",
	"docx:document:readonly":        "读取新版文档",
	"wiki:wiki:readonly":            "读取知识库",
	"contact:user:search":           "按名字找人（给同事发消息时用）",
	"im:chat:readonly":              "列出员工所在的群",
	"im:message:readonly":           "读取员工所在会话的聊天记录",
	"contact:user.base:readonly":    "显示聊天记录里发言人的名字",
	"drive:file:upload":             "把文件存到员工自己的云空间",
	"drive:drive.metadata:readonly": "找到员工云空间的根目录（存文件时用）",
}

// 注入给启用飞书工具的智能体的默认使用指引（管理员可在连接器设置中编辑）。
const PackInstructions = `- 遇到你不确定的名词、项目、人和事，或者问到公司内部的资料、流程、文档，**先调用 search_docs 搜索**，再回答；需要细节时用 read_doc 读原文，回答里附上文档链接。
- 没有调用过 search_docs，就不能说「没搜到」「没有相关资料」。搜过确实没有，再如实说。
- 用户问「我的文档」「我创建的」「最近的文档」，用 search_docs 的 mine / sort 参数列出来，可以不带关键词。
- 用户问群里聊了什么、谁说过什么、让你总结讨论或找某条消息时，用 read_chat 读聊天记录（不确定群名就先用 list_my_chats 查）；「这个群」「刚才」指当前会话，用 chat="current"。问「昨天」「前一天」「某天」聊了什么时，用 date 参数读那一整天，不要用 hours 估算。引用时注明是谁、什么时间说的。
- 你只能看到提问的人本来就有权限的文档。`

func PackToolByName(name string) *PackTool {
	for i := range Pack {
		if Pack[i].Name == name {
			return &Pack[i]
		}
	}
	return nil
}

// 计算员工授权时需要申请的 scope 列表：基础 scope 加上当前已启用工具所需的全部 scope。
func ScopesFor(enabled []string) []string {
	out := slices.Clone(BaseScopes)
	for _, t := range Pack {
		if !slices.Contains(enabled, t.Name) {
			continue
		}
		for _, s := range t.Scopes {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// 查询指定租户当前已启用的飞书工具对应的员工授权 scope 列表。
func (s *Service) userScopes(ctx context.Context, tenantID string) []string {
	on, err := s.q.EnabledPackTools(ctx, query.EnabledPackToolsParams{TenantID: tenantID, Kind: PackKind})
	if err != nil {
		on = nil
	}
	return ScopesFor(on)
}
