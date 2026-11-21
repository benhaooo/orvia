package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// errUnauthorized: the server refused our credentials (HTTP 401).
var errUnauthorized = errors.New("unauthorized")

// endpoint is how to reach one connector as one person.
type endpoint struct {
	URL       string
	Transport string
	// Header gives the headers for each request (shared credential, bearer token, a freshly signed identity).
	Header  func(ctx context.Context) (http.Header, error)
	Timeout time.Duration
}

// session is a live MCP session.
type session struct {
	cs     *mcp.ClientSession
	cancel context.CancelFunc
	// unauthorized is set when the server answered 401 at any point.
	unauthorized *atomic.Bool
	transport    string
}

func (s *session) Close() {
	_ = s.cs.Close()
	s.cancel()
}

// authTransport adds headers to every request and notes a 401.
type authTransport struct {
	header       func(ctx context.Context) (http.Header, error)
	unauthorized *atomic.Bool
}

func (t *authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.header != nil {
		h, err := t.header(r.Context())
		if err != nil {
			return nil, err
		}
		r = r.Clone(r.Context())
		for k, v := range h {
			r.Header[k] = v
		}
	}
	res, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && res.StatusCode == http.StatusUnauthorized {
		t.unauthorized.Store(true)
	}
	return res, err
}

var impl = &mcp.Implementation{Name: "orvia", Title: "Orvia", Version: "1.0"}

// connect opens a session. "auto" tries Streamable HTTP, then the older HTTP+SSE transport. The session lives until
// Close or until ctx ends; the timeout bounds only the handshake.
func connect(ctx context.Context, e endpoint) (*session, error) {
	modes := []string{e.Transport}
	if e.Transport == "" || e.Transport == "auto" {
		modes = []string{"streamable", "sse"}
	}
	var first error
	for _, mode := range modes {
		s, err := connectWith(ctx, e, mode)
		if err == nil {
			return s, nil
		}
		if first == nil {
			first = err
		}
		// A refusal or the caller giving up isn't about the transport.
		if errors.Is(err, errUnauthorized) || ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, first
}

func connectWith(ctx context.Context, e endpoint, mode string) (*session, error) {
	unauthorized := &atomic.Bool{}
	hc := &http.Client{Transport: &authTransport{header: e.Header, unauthorized: unauthorized}}
	var t mcp.Transport
	if mode == "sse" {
		t = &mcp.SSEClientTransport{Endpoint: e.URL, HTTPClient: hc}
	} else {
		t = &mcp.StreamableClientTransport{Endpoint: e.URL, HTTPClient: hc, MaxRetries: 1, DisableStandaloneSSE: true}
	}
	sctx, cancel := context.WithCancel(ctx)
	timedOut := &atomic.Bool{}
	timer := time.AfterFunc(e.Timeout, func() {
		timedOut.Store(true)
		cancel()
	})
	client := mcp.NewClient(impl, &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{}})
	cs, err := client.Connect(sctx, t, nil)
	timer.Stop()
	if err != nil {
		cancel()
		switch {
		case unauthorized.Load():
			return nil, errUnauthorized
		case timedOut.Load():
			return nil, fmt.Errorf("连接超时（%d 秒）", int(e.Timeout.Seconds()))
		}
		return nil, err
	}
	return &session{cs: cs, cancel: cancel, unauthorized: unauthorized, transport: mode}, nil
}

// listTools reads every page of the server's tools.
func listTools(ctx context.Context, s *session) ([]*mcp.Tool, error) {
	var out []*mcp.Tool
	params := &mcp.ListToolsParams{}
	for range 50 {
		res, err := s.cs.ListTools(ctx, params)
		if err != nil {
			return nil, err
		}
		out = append(out, res.Tools...)
		if res.NextCursor == "" {
			break
		}
		params.Cursor = res.NextCursor
	}
	return out, nil
}

const maxResultChars = 20_000

// resultText is what the model reads from a tool result: text as is, structured data as JSON, other content named.
func resultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		switch v := c.(type) {
		case *mcp.TextContent:
			parts = append(parts, v.Text)
		case *mcp.ImageContent:
			parts = append(parts, "[结果里有一张图片，已省略]")
		case *mcp.AudioContent:
			parts = append(parts, "[结果里有一段音频，已省略]")
		case *mcp.ResourceLink:
			name := v.Title
			if name == "" {
				name = v.Name
			}
			parts = append(parts, fmt.Sprintf("[%s](%s)", name, v.URI))
		case *mcp.EmbeddedResource:
			if v.Resource == nil {
				continue
			}
			if v.Resource.Text != "" {
				parts = append(parts, v.Resource.Text)
			} else {
				parts = append(parts, "[结果里有一个文件："+v.Resource.URI+"，已省略]")
			}
		}
	}
	if len(parts) == 0 && res.StructuredContent != nil {
		if b, err := json.Marshal(res.StructuredContent); err == nil {
			parts = append(parts, string(b))
		}
	}
	text := strings.Join(parts, "\n\n")
	if r := []rune(text); len(r) > maxResultChars {
		text = string(r[:maxResultChars]) + fmt.Sprintf("\n\n[结果太长，只保留了前 %d 字]", maxResultChars)
	}
	return text
}

// cleanError is an error as people and the model may see it: no URL query strings (keys sometimes ride there).
func cleanError(err error, rawURL string) string {
	msg := err.Error()
	if u, perr := url.Parse(rawURL); perr == nil && u.RawQuery != "" {
		bare := *u
		bare.RawQuery = ""
		msg = strings.ReplaceAll(msg, rawURL, bare.String())
		msg = strings.ReplaceAll(msg, u.RawQuery, "…")
	}
	if r := []rune(msg); len(r) > 500 {
		msg = string(r[:500]) + "…"
	}
	return msg
}
