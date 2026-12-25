package signin

import (
	"slices"
	"strings"

	"orvia/internal/platform/db/query"
)

// CanJoin 判断没有对应成员的人能否自动加入企业；不能时返回给人看的原因。
// 单点登录、飞书网页登录和给飞书机器人发消息共用这一条规则；已有成员不经过这里。
// verifiedEmail 是经身份源验证的邮箱（没有时为空，例如飞书不提供验证过的邮箱）；
// unverifiedEmail 表示身份源返回了邮箱但没有通过验证（email_verified 不为 true）。
func CanJoin(d query.DeploymentRow, verifiedEmail string, unverifiedEmail bool) (bool, string) {
	if !d.AutoJoin {
		return false, "你还不是这个企业的成员，请联系管理员开通。"
	}
	if len(d.AllowedDomains) == 0 {
		return true, ""
	}
	email := strings.ToLower(strings.TrimSpace(verifiedEmail))
	_, domain, _ := strings.Cut(email, "@")
	if domain != "" && slices.Contains(d.AllowedDomains, domain) {
		return true, ""
	}
	if email == "" && unverifiedEmail {
		return false, "你的邮箱在统一登录里还没验证，请先验证或联系管理员。"
	}
	return false, "只有指定邮箱域名的账号可以加入，请联系管理员。"
}
