// Package feishu talks to Feishu (and Lark): the apps the tenant configured, the open API, cards, employee
// authorization, the bot's long connection, and the small pages around authorization.
package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Error is an open API error with Feishu's numeric code.
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("Feishu %d: %s", e.Code, e.Msg) }

// Code is the Feishu error code of err, or 0.
func Code(err error) int {
	var fe *Error
	if errors.As(err, &fe) {
		return fe.Code
	}
	return 0
}

// UserTokenUnusable are codes meaning the user token can't be used as is: invalid or expired, or a scope the user
// never granted.
var UserTokenUnusable = map[int]bool{99991663: true, 99991668: true, 99991677: true, 99991679: true, 20005: true, 20026: true, 20037: true}

// Hosts of an edition of the platform.
type Hosts struct {
	Open     string
	Accounts string
	Applink  string
}

func HostsFor(edition string) Hosts {
	if edition == "lark" {
		return Hosts{"https://open.larksuite.com", "https://accounts.larksuite.com", "applink.larksuite.com"}
	}
	return Hosts{"https://open.feishu.cn", "https://accounts.feishu.cn", "applink.feishu.cn"}
}

var httpClient = &http.Client{Timeout: 30 * time.Second}

// Client calls the open API as one app (tenant access token, cached) or, with a user token, as an employee.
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

// Call is one request. Path starts with /open-apis.
type Call struct {
	Method string
	Path   string
	Query  url.Values
	Body   any
	// UserToken: call as the employee instead of the app.
	UserToken string
}

// Do sends a request and decodes the whole response body into out (which usually has a Data field).
// A non-zero code becomes an *Error.
func (c *Client) Do(ctx context.Context, call Call, out any) error {
	err := c.do(ctx, call, out)
	if call.UserToken == "" && (Code(err) == 99991663 || Code(err) == 99991661) {
		// The cached app token went stale: get a fresh one and try once more.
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

// Paged is the data of a paged list.
type Paged[T any] struct {
	Data struct {
		Items     []T    `json:"items"`
		HasMore   bool   `json:"has_more"`
		PageToken string `json:"page_token"`
	} `json:"data"`
}

// ListAll follows page tokens, stopping after limit items (0 = no limit).
func ListAll[T any](ctx context.Context, c *Client, call Call, limit int) ([]T, error) {
	var all []T
	q := url.Values{}
	for k, v := range call.Query {
		q[k] = v
	}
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
