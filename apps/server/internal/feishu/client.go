package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("Feishu %d: %s", e.Code, e.Msg) }

func Code(err error) int {
	if fe, ok := errors.AsType[*Error](err); ok {
		return fe.Code
	}
	return 0
}

// 消息接口（发送、回复、更新卡片）里重试也不会成功的错误码：机器人不在群或能力未开、消息已撤回或删除、
// 超过 14 天不能更新、接收者无效或不可用（离职、不在可用范围、屏蔽机器人、无发送权限）、群已解散、消息对机器人不可见或即将自毁。
var permanentCodes = map[int]bool{
	230002: true, 230006: true, 230011: true, 230013: true, 230029: true, 230031: true, 230034: true,
	230035: true, 230050: true, 230053: true, 230110: true, 230111: true, 232009: true,
	CodeAppScopeMissing: true,
}

// 应用身份缺少接口所需的 scope（如上传文件要 im:resource:upload），要管理员在开放平台开通并发布版本，重试等不到。
const CodeAppScopeMissing = 99991672

// Permanent 表示消息发送失败且重试无用；其余错误（网络、超时、限流 230020、服务端错误）可以重试。
func Permanent(err error) bool {
	return permanentCodes[Code(err)] || errors.Is(err, ErrNotConfigured)
}

// 表示员工令牌无效或已过期的飞书错误码。
var tokenRejected = map[int]bool{99991663: true, 99991668: true, 99991677: true, 20005: true, 20026: true, 20037: true}

// 刷新时表示刷新令牌不能用的飞书错误码：不属于这个应用、无效、已过期、已撤销、已用过。
// 其他错误码不能说明令牌无效，例如内部错误（20050）、暂不可用（20072）、应用停用或密钥不对。
// 见 https://open.feishu.cn/document/authentication-management/access-token/refresh-user-access-token
var refreshRefused = map[int]bool{20024: true, 20026: true, 20037: true, 20064: true, 20073: true}

// 令牌本身有效，但缺少本次调用所需的 scope（例如员工授权后管理员才开启新工具，或飞书开放平台尚未开通该权限）。
// 此时不清除已有令牌，其他工具仍可继续使用它。
const CodeScopeMissing = 99991679

// 飞书应用的版本，存在 feishu_app.edition。
const (
	EditionFeishu = "feishu"
	EditionLark   = "lark"
)

type Hosts struct {
	Open     string
	Accounts string
	Applink  string
}

func HostsFor(edition string) Hosts {
	if edition == EditionLark {
		return Hosts{"https://open.larksuite.com", "https://accounts.larksuite.com", "applink.larksuite.com"}
	}
	return Hosts{"https://open.feishu.cn", "https://accounts.feishu.cn", "applink.feishu.cn"}
}

var httpClient = &http.Client{Timeout: 30 * time.Second}

type Client struct {
	appID, appSecret string
	hosts            Hosts

	mu      sync.Mutex
	token   string
	expires time.Time
}

func NewClient(appID, appSecret, edition string) *Client {
	return &Client{appID: appID, appSecret: appSecret, hosts: HostsFor(edition)}
}

type Call struct {
	Method    string
	Path      string
	Query     url.Values
	Body      any
	UserToken string
}

// 发送请求并将完整响应体解码到 out（通常包含 Data 字段）；飞书返回非零 code 时转为 *Error。
func (c *Client) Do(ctx context.Context, call Call, out any) error {
	err := c.do(ctx, call, out)
	if call.UserToken == "" && (Code(err) == 99991663 || Code(err) == 99991661) {
		// 缓存的应用令牌已失效，清空后重新获取并重试一次。
		c.mu.Lock()
		c.token = ""
		c.mu.Unlock()
		err = c.do(ctx, call, out)
	}
	return err
}

func (c *Client) do(ctx context.Context, call Call, out any) error {
	token := call.UserToken
	if token == "" {
		var err error
		if token, err = c.tenantToken(ctx); err != nil {
			return err
		}
	}
	u := c.hosts.Open + call.Path
	if len(call.Query) > 0 {
		u += "?" + call.Query.Encode()
	}
	var body io.Reader
	if call.Body != nil {
		raw, err := json.Marshal(call.Body)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, call.Method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("content-type", "application/json; charset=utf-8")
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return decode(res, out)
}

func decode(res *http.Response, out any) error {
	raw, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return err
	}
	var env struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return fmt.Errorf("feishu: HTTP %d: %.200s", res.StatusCode, raw)
	}
	if env.Code != 0 {
		return &Error{Code: env.Code, Msg: env.Msg}
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("feishu: HTTP %d: %s", res.StatusCode, env.Msg)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *Client) tenantToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	raw, _ := json.Marshal(map[string]string{"app_id": c.appID, "app_secret": c.appSecret})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.hosts.Open+"/open-apis/auth/v3/tenant_access_token/internal", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/json; charset=utf-8")
	res, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var out struct {
		Token  string `json:"tenant_access_token"`
		Expire int    `json:"expire"`
	}
	if err := decode(res, &out); err != nil {
		return "", err
	}
	c.token = out.Token
	c.expires = time.Now().Add(time.Duration(out.Expire)*time.Second - 5*time.Minute)
	return c.token, nil
}

type Paged[T any] struct {
	Data struct {
		Items     []T    `json:"items"`
		HasMore   bool   `json:"has_more"`
		PageToken string `json:"page_token"`
	} `json:"data"`
}

// 按 page_token 自动翻页拉取全部列表项，达到 limit 条后停止（0 表示不限制）。
func ListAll[T any](ctx context.Context, c *Client, call Call, limit int) ([]T, error) {
	var all []T
	q := url.Values{}
	maps.Copy(q, call.Query)
	call.Query = q
	for {
		var page Paged[T]
		if err := c.Do(ctx, call, &page); err != nil {
			return all, err
		}
		all = append(all, page.Data.Items...)
		if !page.Data.HasMore || page.Data.PageToken == "" || (limit > 0 && len(all) >= limit) {
			return all, nil
		}
		q.Set("page_token", page.Data.PageToken)
	}
}
