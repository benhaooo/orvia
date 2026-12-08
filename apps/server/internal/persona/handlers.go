package persona

import (
	"net/http"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Sessions *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/personas", h.Sessions.Required(h.list))
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
	// 形象库仅随新版本构建变化且需立即生效，因此使用 no-cache + ETag 让浏览器每次协商校验而非依赖固定缓存时长。
	w.Header().Set("cache-control", "private, no-cache")
	w.Header().Set("etag", etag)
	if r.Header.Get("if-none-match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	return httpx.RawJSON(w, Library())
}
