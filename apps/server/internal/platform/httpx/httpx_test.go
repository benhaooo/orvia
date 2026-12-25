package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"orvia/internal/platform/apperr"
)

func TestWriteErrorStatus(t *testing.T) {
	cases := []struct {
		err    error
		status int
		msg    string
	}{
		{Unauthorized(), 401, "Unauthorized"},
		{BadRequest("消息不能为空"), 400, "消息不能为空"},
		{apperr.Invalidf("名称必填"), 400, "名称必填"},
		{apperr.ErrNotFound, 404, "Not Found"},
		{errors.New("db down"), 500, "Internal server error"},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		WriteError(w, httptest.NewRequest(http.MethodGet, "/api/x", http.NoBody), c.err)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.msg) {
			t.Errorf("%v: got %d %s", c.err, w.Code, w.Body.String())
		}
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("172.16.0.0/12")}
	for _, tc := range []struct{ name, peer, forwarded, want string }{
		{"direct visitor cannot forge", "203.0.113.5:1000", "10.0.0.1", "203.0.113.5"},
		{"through the proxy", "172.18.0.2:1000", "10.1.2.3", "10.1.2.3"},
		{"forged entries come before the proxy's own", "172.18.0.2:1000", "1.1.1.1, 10.1.2.3", "10.1.2.3"},
		{"IPv4-mapped peer", "[::ffff:172.18.0.2]:1000", "10.1.2.3", "10.1.2.3"},
		{"proxy without the header", "172.18.0.2:1000", "", "172.18.0.2"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
		r.RemoteAddr = tc.peer
		if tc.forwarded != "" {
			r.Header.Set("x-forwarded-for", tc.forwarded)
		}
		if got := ClientIP(r, trusted); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
