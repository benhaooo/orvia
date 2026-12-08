package auth

import "testing"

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
