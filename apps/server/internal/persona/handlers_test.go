package persona

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListRevalidates(t *testing.T) {
	h := &Handlers{}
	rec := httptest.NewRecorder()
	if err := h.list(rec, httptest.NewRequest(http.MethodGet, "/api/personas", http.NoBody), nil); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
		t.Fatalf("first request: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if cc := rec.Header().Get("cache-control"); cc != "private, no-cache" {
		t.Errorf("cache-control %q: browsers must ask again after a deploy", cc)
	}
	tag := rec.Header().Get("etag")
	if tag == "" {
		t.Fatal("no etag")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/personas", http.NoBody)
	req.Header.Set("if-none-match", tag)
	rec = httptest.NewRecorder()
	if err := h.list(rec, req, nil); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Errorf("same library: got %d with %d bytes, want 304 and no body", rec.Code, rec.Body.Len())
	}
}
