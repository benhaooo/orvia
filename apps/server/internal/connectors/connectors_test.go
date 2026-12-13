package connectors

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"orvia/internal/platform/tooldesc"
)

func TestToolKey(t *testing.T) {
	if got := toolKey("crm", "search_orders"); got != "crm__search_orders" {
		t.Fatalf("plain name: %s", got)
	}
	a, b := toolKey("crm", "orders.search"), toolKey("crm", "orders_search")
	if a == b || !strings.HasPrefix(a, "crm__orders_search_") {
		t.Fatalf("changed names must not collide: %s %s", a, b)
	}
	long := toolKey("crm", strings.Repeat("x", 100))
	if len(long) > 64 {
		t.Fatalf("too long: %d", len(long))
	}
}

func TestIdentityToken(t *testing.T) {
	tok := signIdentity("k3y", "https://erp.example.com/mcp?x=1", Person{UserID: "u1", Name: "张三", TenantID: "t1", FeishuOpenID: "ou_1"}, time.Unix(1000, 0))
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %s", tok)
	}
	mac := hmac.New(sha256.New, []byte("k3y"))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) != parts[2] {
		t.Fatal("bad signature")
	}
	body, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c identityClaims
	_ = json.Unmarshal(body, &c)
	if c.Sub != "u1" || c.Name != "张三" || c.Aud != "https://erp.example.com/mcp" || c.Exp-c.Iat != 300 || c.FeishuOpenID != "ou_1" {
		t.Fatalf("claims: %+v", c)
	}
}

type echoIn struct {
	Text string `json:"text"`
}

func demoServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "demo", Version: "1"}, &mcp.ServerOptions{Instructions: "查订单先用订单号"})
	mcp.AddTool(s, &mcp.Tool{Name: "echo", Description: "Echo text", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, Title: "回声"}},
		func(ctx context.Context, req *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "echo: " + in.Text}}}, nil, nil
		})
	return s
}

func requireHeader(h http.Handler, name, value string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(name) != value {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func TestConnectListCall(t *testing.T) {
	srv := demoServer()
	for name, h := range map[string]http.Handler{
		"streamable": mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil),
		"sse":        mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return srv }, nil),
	} {
		t.Run(name, func(t *testing.T) {
			ts := httptest.NewServer(requireHeader(h, "X-Key", "secret"))
			defer ts.Close()
			ctx := context.Background()
			header := func(context.Context) (http.Header, error) { return http.Header{"X-Key": {"secret"}}, nil }

			s, err := connect(ctx, endpoint{URL: ts.URL, Transport: "auto", Header: header, Timeout: 5 * time.Second})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if s.transport != name {
				t.Fatalf("transport %s, want %s", s.transport, name)
			}
			if got := s.cs.InitializeResult().Instructions; got != "查订单先用订单号" {
				t.Fatalf("instructions: %q", got)
			}
			list, err := listTools(ctx, s)
			if err != nil || len(list) != 1 || list[0].Name != "echo" || !list[0].Annotations.ReadOnlyHint {
				t.Fatalf("tools: %v %v", list, err)
			}
			res, err := s.cs.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: json.RawMessage(`{"text":"你好"}`)})
			if err != nil || resultText(res) != "echo: 你好" {
				t.Fatalf("call: %v %v", res, err)
			}

			_, err = connect(ctx, endpoint{URL: ts.URL, Transport: "auto", Timeout: 5 * time.Second})
			if !errors.Is(err, errUnauthorized) {
				t.Fatalf("without the header: %v", err)
			}
		})
	}
}

func TestDiscoverAndRegister(t *testing.T) {
	var base string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource/mcp", scope="read write"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base + "/auth"}})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server/auth", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": base + "/auth", "authorization_endpoint": base + "/auth/authorize",
			"token_endpoint": base + "/auth/token", "registration_endpoint": base + "/auth/register", "response_types_supported": []string{"code"},
		})
	})
	mux.HandleFunc("POST /auth/register", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "c-123"})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	base = ts.URL

	cfg, err := discover(context.Background(), base+"/mcp")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthorizationEndpoint != base+"/auth/authorize" || cfg.TokenEndpoint != base+"/auth/token" || cfg.Scopes != "read write" || cfg.Resource != base+"/mcp" {
		t.Fatalf("discovered: %+v", cfg)
	}
	if _, err := register(context.Background(), cfg, "https://orvia.example.com/cb"); err != nil || cfg.ClientID != "c-123" || cfg.TokenAuth != "none" {
		t.Fatalf("registered: %+v %v", cfg, err)
	}
	u := authorizeURL(cfg, "https://orvia.example.com/cb", "st", "ch")
	if !strings.Contains(u, "code_challenge=ch") || !strings.Contains(u, "resource=") || !strings.Contains(u, "scope=read+write") {
		t.Fatalf("authorize url: %s", u)
	}
}

func TestConfirmBodyAndCleanError(t *testing.T) {
	body := confirmBody("客户系统", "创建订单", tooldesc.Desc{}, json.RawMessage(`{"qty":2,"name":"A"}`))
	if !strings.Contains(body, "- name：A") || !strings.Contains(body, "- qty：2") {
		t.Fatal(body)
	}
	msg := cleanError(testError(`Post "https://mcp.amap.com/mcp?key=abc": dial tcp`), "https://mcp.amap.com/mcp?key=abc")
	if strings.Contains(msg, "abc") {
		t.Fatal(msg)
	}
}

type testError string

func (e testError) Error() string { return string(e) }

func TestValidIconURL(t *testing.T) {
	if v, err := validIconURL(" https://example.com/logo.png "); err != nil || *v != "https://example.com/logo.png" {
		t.Fatalf("https: %v %v", v, err)
	}
	if v, err := validIconURL(""); v != nil || err != nil {
		t.Fatalf("empty: %v %v", v, err)
	}
	for _, bad := range []string{"javascript:alert(1)", "data:image/png;base64,AAAA", "logo.png", "ftp://example.com/a.png"} {
		if _, err := validIconURL(bad); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}
