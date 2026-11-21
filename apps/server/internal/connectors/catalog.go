// Package connectors are MCP servers a company connects: the admin adds one (address, how to authenticate), picks
// which of its tools agents may use, and agents call them during runs as the employee or with the company's
// credential.
package connectors

// How a connector authenticates.
const (
	// AuthNone: no credential (internal or public services).
	AuthNone = "none"
	// AuthShared: one header the admin enters (an API key or token), the same for everyone.
	AuthShared = "shared"
	// AuthUserOAuth: each employee authorizes with their own account (MCP OAuth).
	AuthUserOAuth = "user_oauth"
	// AuthIdentity: Orvia signs who the employee is; the company's own server checks the signature.
	AuthIdentity = "identity"
)

var authModes = map[string]bool{AuthNone: true, AuthShared: true, AuthUserOAuth: true, AuthIdentity: true}

var transports = map[string]bool{"auto": true, "streamable": true, "sse": true}

// Template prefills the form for a well-known MCP server.
type Template struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Transport   string `json:"transport"`
	Auth        string `json:"auth"`
	// Hint says what the admin still has to do.
	Hint string `json:"hint"`
}

// Templates are offered when adding a connector; the admin can change any field.
var Templates = []Template{
	{"custom", "自建服务", "", "公司自己的系统，通过 MCP 协议提供工具。", "", "auto", AuthIdentity,
		"填写服务地址。选「身份透传」时，Orvia 每次调用都带上签名的员工身份，服务端校验签名后按这个员工的权限返回数据。"},
	{"notion", "Notion", "notion", "搜索和读写 Notion 页面与数据库。", "https://mcp.notion.com/mcp", "streamable", AuthUserOAuth,
		"员工第一次用到时用自己的 Notion 账号授权。"},
	{"linear", "Linear", "linear", "查询和更新 Linear 的问题、项目和周期。", "https://mcp.linear.app/mcp", "streamable", AuthUserOAuth,
		"员工第一次用到时用自己的 Linear 账号授权。"},
	{"atlassian", "Jira 与 Confluence", "atlassian", "查询 Jira 问题、读写 Confluence 页面。", "https://mcp.atlassian.com/v1/mcp", "streamable", AuthUserOAuth,
		"员工第一次用到时用自己的 Atlassian 账号授权。"},
	{"sentry", "Sentry", "sentry", "查看错误、问题和发布情况。", "https://mcp.sentry.dev/mcp", "streamable", AuthUserOAuth,
		"员工第一次用到时用自己的 Sentry 账号授权。"},
	{"github", "GitHub", "github", "查询仓库、问题和拉取请求。", "https://api.githubcopilot.com/mcp/", "streamable", AuthShared,
		"在 GitHub 创建一个个人访问令牌（PAT），填到请求头的值里：Bearer 加上令牌。所有员工共用这个令牌的权限。"},
	{"amap", "高德地图", "amap", "地点搜索、路线规划、天气查询。", "https://mcp.amap.com/mcp?key=在这里填高德Key", "streamable", AuthNone,
		"在高德开放平台申请 Web 服务 Key，替换地址里的「在这里填高德Key」。"},
}
