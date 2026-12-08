package connectors

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"time"
)

// IdentityHeader 在身份透传模式（auth = "identity"）下携带员工身份，值为使用连接器密钥签名的 HS256 JWT，有效期 5 分钟。
const IdentityHeader = "X-Orvia-Identity"

const identityTTL = 5 * time.Minute

type Person struct {
	UserID       string
	Name         string
	TenantID     string
	Email        string
	SSOIssuer    string
	SSOSubject   string
	FeishuAppID  string
	FeishuOpenID string
	FeishuUnion  string
}

type identityClaims struct {
	Iss    string `json:"iss"`
	Aud    string `json:"aud"`
	Sub    string `json:"sub"`
	Name   string `json:"name"`
	Tenant string `json:"tenant"`
	Email  string `json:"email,omitempty"`
	// 企业单点登录身份（OIDC iss 与 sub），供共用同一套 SSO 的外部系统关联用户。
	SSOIssuer    string `json:"sso_iss,omitempty"`
	SSOSubject   string `json:"sso_sub,omitempty"`
	FeishuAppID  string `json:"feishu_app_id,omitempty"`
	FeishuOpenID string `json:"feishu_open_id,omitempty"`
	FeishuUnion  string `json:"feishu_union_id,omitempty"`
	Iat          int64  `json:"iat"`
	Exp          int64  `json:"exp"`
	Jti          string `json:"jti"`
}

// audience 去掉连接器地址的 query 和 fragment 作为 JWT 的 aud，避免查询参数（如密钥）混入受众校验。
func audience(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

func signIdentity(key string, connectorURL string, p Person, now time.Time) string {
	jti := make([]byte, 12)
	_, _ = rand.Read(jti)
	c := identityClaims{Iss: "orvia", Aud: audience(connectorURL), Sub: p.UserID, Name: p.Name, Tenant: p.TenantID,
		Email: p.Email, SSOIssuer: p.SSOIssuer, SSOSubject: p.SSOSubject,
		FeishuAppID: p.FeishuAppID, FeishuOpenID: p.FeishuOpenID, FeishuUnion: p.FeishuUnion,
		Iat: now.Unix(), Exp: now.Add(identityTTL).Unix(), Jti: hex.EncodeToString(jti)}
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body, _ := json.Marshal(c)
	signing := header + "." + enc.EncodeToString(body)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil))
}

func newIdentityKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
