// Package sandbox gives agents a computer: one isolated Linux sandbox per conversation, where the model runs
// commands and makes files.
//
// Sandboxes come from an E2B-compatible service (CubeSandbox in our deployments). Its control API creates,
// resumes, pauses and kills sandboxes; envd, the agent inside each sandbox, runs commands and moves files. envd is
// reached through the service's proxy, which routes by host name: <port>-<sandbox id>.<domain>.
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

// envdPort is where envd listens inside a sandbox.
const envdPort = 49983

var (
	// ErrGone: the sandbox no longer exists (killed, expired).
	ErrGone = errors.New("sandbox is gone")
	// ErrNoCapacity: the service has no room for another running sandbox right now.
	ErrNoCapacity = errors.New("no capacity for another sandbox")
)

// Endpoint is how to reach the sandbox service.
type Endpoint struct {
	// APIURL is the control API, e.g. http://127.0.0.1:3000.
	APIURL string
	APIKey string
	// ProxyURL reaches envd inside sandboxes, e.g. http://127.0.0.1:80; Domain is the routing domain (cube.app).
	ProxyURL string
	Domain   string
}

// Client talks to the sandbox service.
type Client struct {
	ep Endpoint
	hc *http.Client
}

func NewClient(ep Endpoint) *Client {
	ep.APIURL = strings.TrimRight(ep.APIURL, "/")
	ep.ProxyURL = strings.TrimRight(ep.ProxyURL, "/")
	return &Client{ep: ep, hc: sandboxHTTP}
}

// sandboxHTTP is shared by every client: a stuck sandbox service must not hold a run (and the conversation's lock)
// forever, so connecting and waiting for an answer to start are bounded. Commands stream for as long as they run;
// their own deadline comes from the caller's context.
var sandboxHTTP = &http.Client{Transport: &http.Transport{
	Proxy:                 nil,
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   10 * time.Second,
	ResponseHeaderTimeout: 2 * time.Minute,
	IdleConnTimeout:       90 * time.Second,
	MaxIdleConnsPerHost:   16,
}}

// Sandbox is a handle on one running sandbox.
type Sandbox struct {
	ID    string
	token string
	c     *Client
}

// Info is a sandbox as the service lists it.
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

// CreateOptions describe a new sandbox.
type CreateOptions struct {
	Template string
	// Idle: the sandbox pauses itself this long after the last connect, keeping its files and memory.
	Idle     time.Duration
	Metadata map[string]string
	// Network is open, allowlist (only AllowDomains) or closed. Private addresses are never reachable.
	Network      string
	AllowDomains []string
}

// privateNets are addresses a sandbox never reaches: the host, its neighbours, cloud metadata.
var privateNets = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10", "127.0.0.0/8"}

// Create starts a sandbox from a template.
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
	return sbx, sbx.ready(ctx)
}

// ready waits until envd inside the sandbox answers: for about a second after the service says a sandbox was
// created or resumed, the proxy cannot reach it yet and answers as if it were gone.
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
		var ee *envdError
		if errors.As(err, &ee) {
			return nil // envd answered, if not with a health page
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

// Connect resumes a paused sandbox (or attaches to a running one) and resets its idle timer.
func (c *Client) Connect(ctx context.Context, id string, idle time.Duration) (*Sandbox, error) {
	var res createResponse
	if err := c.api(ctx, http.MethodPost, "/v2/sandboxes/"+url.PathEscape(id)+"/connect", map[string]any{"timeout": int(idle.Seconds())}, &res); err != nil {
		return nil, err
	}
	if res.SandboxID == "" {
		res.SandboxID = id
	}
	sbx := &Sandbox{ID: res.SandboxID, token: res.EnvdAccessToken, c: c}
	return sbx, sbx.ready(ctx)
}

// Kill destroys a sandbox and its files. A sandbox already gone is fine.
func (c *Client) Kill(ctx context.Context, id string) error {
	err := c.api(ctx, http.MethodDelete, "/sandboxes/"+url.PathEscape(id), nil, nil)
	if errors.Is(err, ErrGone) {
		return nil
	}
	return err
}

// List is every sandbox the service holds, running or paused.
func (c *Client) List(ctx context.Context) ([]Info, error) {
	var out []Info
	err := c.api(ctx, http.MethodGet, "/sandboxes", nil, &out)
	return out, err
}

// Template is a sandbox template the service can create sandboxes from.
type Template struct {
	ID        string    `json:"templateID"`
	Aliases   []string  `json:"aliases"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	// CPU (millicores) and MemoryMB, from the template's replicas when the service reports them.
	CPU      int `json:"cpu"`
	MemoryMB int `json:"memoryMB"`
}

// Templates lists the templates, with their size when the service gives it (CubeSandbox: "cpu=1000m,mem=512Mi"
// on each replica of GET /templates/{id}).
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

// parseSpec reads "cpu=1000m,mem=512Mi" (or 2Gi).
func parseSpec(spec string) (cpu, memMB int) {
	for _, kv := range strings.Split(spec, ",") {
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

// Ping checks the control API answers.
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

// apiError is the sandbox service answering with an error status.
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

// envd builds a request to envd inside the sandbox.
func (s *Sandbox) envd(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.c.ep.ProxyURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Host = fmt.Sprintf("%d-%s.%s", envdPort, s.ID, s.c.ep.Domain)
	req.Header.Set("E2b-Sandbox-Id", s.ID)
	req.Header.Set("E2b-Sandbox-Port", fmt.Sprint(envdPort))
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

// NotFound reports whether err is envd saying a path does not exist.
func NotFound(err error) bool {
	var e *envdError
	return errors.As(err, &e) && e.status == http.StatusNotFound
}
