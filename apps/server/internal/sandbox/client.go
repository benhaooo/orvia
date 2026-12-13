// sandbox 包为智能体提供隔离的运行环境：每个会话对应一个独立的 Linux 沙箱，供模型执行命令和读写文件。
//
// 沙箱由兼容 E2B 协议的服务（实际部署使用 CubeSandbox）提供。控制面 API 负责创建、恢复、暂停和销毁沙箱；
// 沙箱内部的代理进程 envd 负责执行命令和传输文件，请求通过服务代理按 <port>-<sandbox id>.<domain> 的 Host 路由转发到 envd。
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const envdPort = 49983

var (
	ErrGone       = errors.New("sandbox is gone")
	ErrNoCapacity = errors.New("no capacity for another sandbox")
)

type Endpoint struct {
	APIURL   string
	APIKey   string
	ProxyURL string
	Domain   string
}

type Client struct {
	ep Endpoint
	hc *http.Client
}

func NewClient(ep Endpoint) *Client {
	ep.APIURL = strings.TrimRight(ep.APIURL, "/")
	ep.ProxyURL = strings.TrimRight(ep.ProxyURL, "/")
	return &Client{ep: ep, hc: sandboxHTTP}
}

// sandboxHTTP 由所有客户端共享：建连与等待响应头必须设超时上限，防止沙箱服务卡死时无限期占住一次 run（以及会话锁）。
// 命令输出按流式持续返回，执行总超时由调用方的 context 控制。
var sandboxHTTP = &http.Client{Transport: &http.Transport{
	Proxy:                 nil,
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   10 * time.Second,
	ResponseHeaderTimeout: 2 * time.Minute,
	IdleConnTimeout:       90 * time.Second,
	MaxIdleConnsPerHost:   16,
}}

type Sandbox struct {
	ID    string
	token string
	c     *Client
}

type Info struct {
	ID        string            `json:"sandboxID"`
	Template  string            `json:"alias"`
	State     string            `json:"state"`
	StartedAt time.Time         `json:"startedAt"`
	MemoryMB  int               `json:"memoryMB"`
	CPUCount  int               `json:"cpuCount"`
	Metadata  map[string]string `json:"metadata"`
}

type createResponse struct {
	SandboxID       string `json:"sandboxID"`
	EnvdAccessToken string `json:"envdAccessToken"`
}

type CreateOptions struct {
	Template string
	Idle     time.Duration
	Metadata map[string]string
	// Network 取值为 open、allowlist（仅允许 AllowDomains）或 closed；无论哪种模式均禁止访问内网地址。
	Network      string
	AllowDomains []string
}

// privateNets 禁止沙箱访问的地址段：宿主机、同网段邻居及云元数据服务。
var privateNets = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10", "127.0.0.0/8"}

func (c *Client) Create(ctx context.Context, o CreateOptions) (*Sandbox, error) {
	body := map[string]any{
		"templateID":            o.Template,
		"timeout":               int(o.Idle.Seconds()),
		"metadata":              o.Metadata,
		"autoPause":             true,
		"allow_internet_access": o.Network != "closed",
	}
	switch o.Network {
	case "allowlist":
		body["network"] = map[string]any{"allowOut": o.AllowDomains, "denyOut": []string{"0.0.0.0/0"}}
	case "open":
		body["network"] = map[string]any{"denyOut": privateNets}
	}
	var res createResponse
	if err := c.api(ctx, http.MethodPost, "/v2/sandboxes", body, &res); err != nil {
		return nil, err
	}
	sbx := &Sandbox{ID: res.SandboxID, token: res.EnvdAccessToken, c: c}
	err := sbx.ready(ctx)
	return sbx, err
}

// ready 轮询等待沙箱内的 envd 就绪：沙箱创建或恢复刚返回后的约 1 秒内，代理尚未建立路由，会直接返回类似沙箱不存在的错误。
func (s *Sandbox) ready(ctx context.Context) error {
	deadline := time.Now().Add(20 * time.Second)
	for {
		req, err := s.envd(ctx, http.MethodGet, "/health", nil)
		if err != nil {
			return err
		}
		res, err := s.do(req)
		if err == nil {
			res.Body.Close()
			return nil
		}
		if _, ok := errors.AsType[*envdError](err); ok {
			return nil // 只要 envd 本身给出了 HTTP 响应，即说明路由已通
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("sandbox did not come up: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (c *Client) Connect(ctx context.Context, id string, idle time.Duration) (*Sandbox, error) {
	var res createResponse
	if err := c.api(ctx, http.MethodPost, "/v2/sandboxes/"+url.PathEscape(id)+"/connect", map[string]any{"timeout": int(idle.Seconds())}, &res); err != nil {
		return nil, err
	}
	if res.SandboxID == "" {
		res.SandboxID = id
	}
	sbx := &Sandbox{ID: res.SandboxID, token: res.EnvdAccessToken, c: c}
	err := sbx.ready(ctx)
	return sbx, err
}

func (c *Client) Kill(ctx context.Context, id string) error {
	err := c.api(ctx, http.MethodDelete, "/sandboxes/"+url.PathEscape(id), nil, nil)
	if errors.Is(err, ErrGone) {
		return nil
	}
	return err
}

func (c *Client) List(ctx context.Context) ([]Info, error) {
	var out []Info
	err := c.api(ctx, http.MethodGet, "/sandboxes", nil, &out)
	return out, err
}

type Template struct {
	ID        string    `json:"templateID"`
	Aliases   []string  `json:"aliases"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	// CPU（毫核）和 MemoryMB，仅当服务端返回了模板副本规格时才有值。
	CPU      int `json:"cpu"`
	MemoryMB int `json:"memoryMB"`
}

// Templates 列出可用模板；若服务端在 GET /templates/{id} 的副本信息中返回了规格（CubeSandbox 格式为 "cpu=1000m,mem=512Mi"），则一并解析填充。
func (c *Client) Templates(ctx context.Context) ([]Template, error) {
	var out []Template
	if err := c.api(ctx, http.MethodGet, "/templates", nil, &out); err != nil {
		return nil, err
	}
	for i := range out {
		var d struct {
			Replicas []struct {
				Spec string `json:"spec"`
			} `json:"replicas"`
		}
		if c.api(ctx, http.MethodGet, "/templates/"+url.PathEscape(out[i].ID), nil, &d) != nil || len(d.Replicas) == 0 {
			continue
		}
		out[i].CPU, out[i].MemoryMB = parseSpec(d.Replicas[0].Spec)
	}
	return out, nil
}

func parseSpec(spec string) (cpu, memMB int) {
	for kv := range strings.SplitSeq(spec, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(kv), "=")
		switch k {
		case "cpu":
			if n, err := strconv.Atoi(strings.TrimSuffix(v, "m")); err == nil {
				cpu = n
				if !strings.HasSuffix(v, "m") {
					cpu = n * 1000
				}
			}
		case "mem":
			switch {
			case strings.HasSuffix(v, "Gi"):
				n, _ := strconv.Atoi(strings.TrimSuffix(v, "Gi"))
				memMB = n << 10
			case strings.HasSuffix(v, "Mi"):
				memMB, _ = strconv.Atoi(strings.TrimSuffix(v, "Mi"))
			}
		}
	}
	return cpu, memMB
}

func (c *Client) Ping(ctx context.Context) error {
	_, err := c.List(ctx)
	return err
}

func (c *Client) api(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.ep.APIURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.ep.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("sandbox service: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("sandbox service: %w", err)
	}
	if res.StatusCode == http.StatusNotFound {
		return ErrGone
	}
	if res.StatusCode >= 300 {
		msg := apiMessage(raw)
		if strings.Contains(msg, "no more resource") || res.StatusCode == http.StatusTooManyRequests {
			return ErrNoCapacity
		}
		return &apiError{status: res.StatusCode, msg: msg}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return fmt.Sprintf("sandbox service: %d %s", e.status, e.msg) }

func apiMessage(raw []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Message != "" {
		return e.Message
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

func (s *Sandbox) envd(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.c.ep.ProxyURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Host = fmt.Sprintf("%d-%s.%s", envdPort, s.ID, s.c.ep.Domain)
	req.Header.Set("E2b-Sandbox-Id", s.ID)
	req.Header.Set("E2b-Sandbox-Port", strconv.Itoa(envdPort))
	if s.token != "" {
		req.Header.Set("X-Access-Token", s.token)
	}
	return req, nil
}

func (s *Sandbox) do(req *http.Request) (*http.Response, error) {
	res, err := s.c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sandbox: %w", err)
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusNotFound && strings.Contains(string(raw), "sandbox") {
			return nil, ErrGone
		}
		return nil, &envdError{status: res.StatusCode, msg: apiMessage(raw)}
	}
	return res, nil
}

type envdError struct {
	status int
	msg    string
}

func (e *envdError) Error() string { return fmt.Sprintf("sandbox: %d %s", e.status, e.msg) }

func NotFound(err error) bool {
	var e *envdError
	return errors.As(err, &e) && e.status == http.StatusNotFound
}
