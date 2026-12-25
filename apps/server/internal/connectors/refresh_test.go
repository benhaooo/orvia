package connectors

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tokens"
)

// 回归：对方临时故障或限流时，以前当作拒绝，删掉员工还有效的授权。只有明确说刷新令牌不能用时才删。
func TestOnlyARefusedRefreshDropsTheAuthorization(t *testing.T) {
	pool := dbtest.Pool(t)
	box := crypto.New("test")
	scalar := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	var status int
	var contentType, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("refresh_token") != "刷新令牌" {
			t.Errorf("refresh token %q", r.FormValue("refresh_token"))
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	me := scalar(`insert into users (name) values ('甲') returning id`)
	oauth, _ := json.Marshal(oauthConfig{AuthorizationEndpoint: srv.URL + "/authorize", TokenEndpoint: srv.URL + "/token", ClientID: "orvia", Manual: true})
	id := scalar(`insert into connectors (slug, name, url, auth, oauth) values ('wiki', '知识库', $1, 'user_oauth', $2) returning id`, srv.URL, oauth)
	s := New(pool, box, "https://orvia.test")
	c, err := query.New(pool).ConnectorByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	const jsonType, formType = "application/json", "application/x-www-form-urlencoded"
	for _, x := range []struct {
		name   string
		status int
		typ    string
		body   string
		// 是否明确拒绝。
		refused bool
	}{
		{"invalid grant", 400, jsonType, `{"error":"invalid_grant","error_description":"revoked"}`, true},
		{"invalid grant as a form", 400, formType, "error=invalid_grant", true},
		{"GitHub", 200, formType, "error=bad_refresh_token", true},
		{"Slack", 200, jsonType, `{"ok":false,"error":"invalid_refresh_token"}`, true},
		{"server error", 500, jsonType, `{"error":"server_error"}`, false},
		{"unavailable", 400, jsonType, `{"error":"temporarily_unavailable"}`, false},
		{"unavailable with a misleading code", 503, jsonType, `{"error":"invalid_grant"}`, false},
		{"rate limited", 429, jsonType, `{"error":"invalid_grant"}`, false},
		{"rate limited, no body", 429, "text/plain", `slow down`, false},
		{"bad gateway page", 502, "text/html", `<html>`, false},
		{"client misconfigured", 401, jsonType, `{"error":"invalid_client"}`, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			status, contentType, body = x.status, x.typ, x.body
			if err := (grant{s, &c, me}).Save(t.Context(), s.q, tokens.Seal(box, &tokens.Issued{AccessToken: "旧的", ExpiresIn: 60, RefreshToken: "刷新令牌", Scope: "read"})); err != nil {
				t.Fatal(err)
			}
			_, err := s.accessToken(t.Context(), &c, me)
			if err == nil || errors.Is(err, tokens.ErrUnauthorized) != x.refused {
				t.Errorf("err = %v", err)
			}
			if left := scalar(`select count(*)::text from connector_tokens`); (left == "0") != x.refused {
				t.Errorf("%s authorizations left", left)
			}
		})
	}

	// 恢复之后照常刷新，响应里没有的内容保留。
	status, contentType, body = 200, jsonType, `{"access_token":"新的","expires_in":3600}`
	if token, err := s.accessToken(t.Context(), &c, me); err != nil || token != "新的" {
		t.Fatal(token, err)
	}
	row, err := s.q.LockConnectorToken(t.Context(), query.LockConnectorTokenParams{ConnectorID: id, UserID: me})
	if err != nil {
		t.Fatal(err)
	}
	if refresh, _ := box.Decrypt(*row.RefreshToken); refresh != "刷新令牌" || row.Scope != "read" || time.Until(*row.ExpiresAt) < 50*time.Minute {
		t.Fatalf("refresh token %q, scope %q, expires %v", refresh, row.Scope, row.ExpiresAt)
	}
}
