package feishu

// Scope 是一项要在飞书开放平台开通的权限。
type Scope struct {
	Scope string `json:"scope"`
	// 给管理员看的用途。
	Label string `json:"label"`
}

// BaseScopes 是员工授权时总要申请的用户身份权限，另外再加上开着的飞书工具需要的。
var BaseScopes = []Scope{
	{"offline_access", "保持授权（刷新令牌），员工不用反复授权"},
	{"auth:user.id:read", "识别授权的是哪位员工"},
}
