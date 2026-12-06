package persona

import (
	"net/http"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

// Handlers serve the character library to signed-in people (the web app draws every agent from it).
type Handlers struct {
	Sessions *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/personas", h.Sessions.Required(h.list))
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
	// The library changes only with a new build, but then at once: browsers keep it and ask each time whether it is
	// still the same (no-cache + ETag), rather than trusting a copy for some time.
	w.Header().Set("cache-control", "private, no-cache")
	w.Header().Set("etag", etag)
	if r.Header.Get("if-none-match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	return httpx.RawJSON(w, Library())
}
