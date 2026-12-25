package signin

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"golang.org/x/oauth2"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/query"
)

// fakeIdP 模拟 OIDC 身份源：token 端点会先校验 PKCE verifier 与测试注册的 challenge 是否匹配，再返回 idToken() 签发的令牌。
type fakeIdP struct {
	*httptest.Server
	key       *rsa.PrivateKey
	challenge string
	idToken   func(issuer string) string
}

func newIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{key: key}
	disc := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: "k1", Algorithm: "RS256"}}}
	mux := http.NewServeMux()
	mux.Handle("/", disc)
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || r.Form.Get("code") != "the-code" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": f.idToken(f.URL)})
	})
	f.Server = httptest.NewServer(mux)
	disc.SetIssuer(f.URL)
	t.Cleanup(f.Close)
	return f
}

func (f *fakeIdP) sign(claims map[string]any) string {
	raw, _ := json.Marshal(claims)
	return oidctest.SignIDToken(f.key, "k1", "RS256", string(raw))
}

func (f *fakeIdP) claims(issuer string, extra map[string]any) map[string]any {
	c := map[string]any{"iss": issuer, "aud": "client-1", "sub": "u-42", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": "n-1"}
	maps.Copy(c, extra)
	return c
}

func (f *fakeIdP) exchange(t *testing.T) (*Claims, error) {
	t.Helper()
	ctx := context.Background()
	op, err := oidc.NewProvider(ctx, f.URL)
	if err != nil {
		t.Fatal(err)
	}
	verifier := oauth2.GenerateVerifier()
	sum := sha256.Sum256([]byte(verifier))
	f.challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	cfg := &oauth2.Config{ClientID: "client-1", ClientSecret: "s", Endpoint: op.Endpoint(), RedirectURL: "http://x/cb"}
	return Exchange(ctx, op, cfg, "the-code", verifier, "n-1")
}

func TestExchange(t *testing.T) {
	f := newIdP(t)
	f.idToken = func(iss string) string {
		return f.sign(f.claims(iss, map[string]any{"email": "Li@Example.com", "email_verified": "true", "name": "李雷"}))
	}
	c, err := f.exchange(t)
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "u-42" || !c.EmailVerified || c.Name != "李雷" {
		t.Fatalf("claims: %+v", c)
	}

	bad := map[string]func(iss string) string{
		"nonce":    func(iss string) string { return f.sign(f.claims(iss, map[string]any{"nonce": "other"})) },
		"audience": func(iss string) string { return f.sign(f.claims(iss, map[string]any{"aud": "someone-else"})) },
		"issuer":   func(iss string) string { return f.sign(f.claims("https://evil.example", nil)) },
		"expired": func(iss string) string {
			return f.sign(f.claims(iss, map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}))
		},
		"signature": func(iss string) string {
			other, _ := rsa.GenerateKey(rand.Reader, 2048)
			raw, _ := json.Marshal(f.claims(iss, nil))
			return oidctest.SignIDToken(other, "k1", "RS256", string(raw))
		},
	}
	for name, tok := range bad {
		f.idToken = tok
		if _, err := f.exchange(t); err == nil {
			t.Errorf("%s: accepted a bad id_token", name)
		}
	}
}

func TestEmailVerifiedForms(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"sub":"a","email_verified":true}`:    true,
		`{"sub":"a","email_verified":"true"}`:  true,
		`{"sub":"a","email_verified":"false"}`: false,
		`{"sub":"a","email_verified":false}`:   false,
		`{"sub":"a"}`:                          false,
	} {
		var c Claims
		if err := json.Unmarshal([]byte(raw), &c); err != nil || c.EmailVerified != want || c.Subject != "a" {
			t.Errorf("%s: %+v %v", raw, c, err)
		}
	}
}

func TestCanJoin(t *testing.T) {
	const (
		closed     = "你还不是这个企业的成员，请联系管理员开通。"
		domains    = "只有指定邮箱域名的账号可以加入，请联系管理员。"
		unverified = "你的邮箱在统一登录里还没验证，请先验证或联系管理员。"
	)
	for _, tc := range []struct {
		name       string
		d          query.DeploymentRow
		email      string
		unverified bool
		wantOK     bool
		wantReason string
	}{
		{name: "open with verified email", d: query.DeploymentRow{AutoJoin: true}, email: "a@example.com", wantOK: true},
		{name: "open without email (feishu)", d: query.DeploymentRow{AutoJoin: true}, wantOK: true},
		{name: "open ignores unverified email", d: query.DeploymentRow{AutoJoin: true}, unverified: true, wantOK: true},
		{name: "domain matches first", d: query.DeploymentRow{AutoJoin: true, AllowedDomains: []string{"example.com", "corp.org"}}, email: "a@example.com", wantOK: true},
		{name: "domain matches second", d: query.DeploymentRow{AutoJoin: true, AllowedDomains: []string{"example.com", "corp.org"}}, email: "b@corp.org", wantOK: true},
		{name: "domain matches case-insensitively", d: query.DeploymentRow{AutoJoin: true, AllowedDomains: []string{"example.com"}}, email: "A@Example.COM", wantOK: true},
		{name: "subdomain does not match", d: query.DeploymentRow{AutoJoin: true, AllowedDomains: []string{"example.com"}}, email: "a@sub.example.com", wantReason: domains},
		{name: "domain mismatch", d: query.DeploymentRow{AutoJoin: true, AllowedDomains: []string{"example.com"}}, email: "a@evil.com", wantReason: domains},
		{name: "domain set blocks feishu or missing email", d: query.DeploymentRow{AutoJoin: true, AllowedDomains: []string{"example.com"}}, wantReason: domains},
		{name: "domain set with unverified email", d: query.DeploymentRow{AutoJoin: true, AllowedDomains: []string{"example.com"}}, unverified: true, wantReason: unverified},
		{name: "auto join off blocks verified email", d: query.DeploymentRow{AutoJoin: false}, email: "a@example.com", wantReason: closed},
		{name: "auto join off blocks feishu", d: query.DeploymentRow{AutoJoin: false}, wantReason: closed},
		{name: "auto join off blocks unverified email", d: query.DeploymentRow{AutoJoin: false, AllowedDomains: []string{"example.com"}}, unverified: true, wantReason: closed},
		{name: "auto join off blocks matching domain", d: query.DeploymentRow{AutoJoin: false, AllowedDomains: []string{"example.com"}}, email: "a@example.com", wantReason: closed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, reason := CanJoin(tc.d, tc.email, tc.unverified)
			if ok != tc.wantOK || reason != tc.wantReason {
				t.Fatalf("CanJoin() = (%v, %q), want (%v, %q)", ok, reason, tc.wantOK, tc.wantReason)
			}
		})
	}
}

func TestNormalizeDomains(t *testing.T) {
	got, err := normalizeDomains([]string{" @Example.COM", "example.com", "", "corp.org"})
	if err != nil || fmt.Sprint(got) != "[example.com corp.org]" {
		t.Fatalf("got=%v err=%v", got, err)
	}
	for _, bad := range []string{"a@b.com", "localhost", "a b.com", "a/b.com"} {
		if _, err := normalizeDomains([]string{bad}); err == nil {
			t.Errorf("accepted bad domain %q", bad)
		}
	}
}

func TestValidateProvider(t *testing.T) {
	p, err := validateProvider(ProviderInput{
		Name: "使用公司账号登录", Issuer: "https://id.example.com/", ClientID: "c", Scopes: "profile email",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.issuer != "https://id.example.com" || p.scopes != "openid profile email" {
		t.Fatalf("%+v", p)
	}
	for _, in := range []ProviderInput{
		{Name: "x", Issuer: "http://id.example.com", ClientID: "c"},
		{Name: "x", Issuer: "not a url", ClientID: "c"},
		{Name: "", Issuer: "https://id.example.com", ClientID: "c"},
		{Name: "x", Issuer: "https://id.example.com", ClientID: ""},
	} {
		if _, err := validateProvider(in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
	if _, err := validateProvider(ProviderInput{Name: "x", Issuer: "http://localhost:8080/realms/a", ClientID: "c"}); err != nil {
		t.Errorf("local http issuer: %v", err)
	}
}

func TestSetupCode(t *testing.T) {
	a := New(nil, crypto.New("k1"), nil, "")
	code := a.SetupCode()
	if len(code) != 14 || code != New(nil, crypto.New("k1"), nil, "").SetupCode() || code == New(nil, crypto.New("k2"), nil, "").SetupCode() {
		t.Fatalf("code %q", code)
	}
	if normalizeCode(strings.ToLower(strings.ReplaceAll(code, "-", " "))) != normalizeCode(code) {
		t.Fatal("normalize")
	}
}

func TestNormalizeEmail(t *testing.T) {
	if e, err := NormalizeEmail(" Li@Example.COM "); err != nil || e != "li@example.com" {
		t.Fatal(e, err)
	}
	for _, bad := range []string{"", "li", "李 <li@example.com>", "li@example.com, b@example.com"} {
		if _, err := NormalizeEmail(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
