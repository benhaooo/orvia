package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"/c/1?x=2":                        "/c/1?x=2",
		"/api/connectors/oauth/start?s=a": "/api/connectors/oauth/start?s=a",
		"":                                "/",
		"https://evil.example":            "/",
		"//evil.example":                  "/",
		"/\\evil.example":                 "/",
		"evil":                            "/",
	} {
		if got := SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogoutChecksOrigin(t *testing.T) {
	mux := http.NewServeMux()
	New(nil, "https://orvia.example").Register(mux)

	req := httptest.NewRequest(http.MethodPost, "https://orvia.example/api/auth/logout", http.NoBody)
	req.Header.Set("origin", "https://evil.example")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site logout: %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "https://orvia.example/api/auth/logout", http.NoBody)
	req.Header.Set("origin", "https://orvia.example")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	c := rec.Result().Cookies()
	if rec.Code != http.StatusOK || len(c) != 1 || !c[0].HttpOnly || !c[0].Secure || c[0].MaxAge >= 0 {
		t.Fatalf("same-site logout: %d %+v", rec.Code, c)
	}
}
