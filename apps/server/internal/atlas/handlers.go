package atlas

import (
	"net/http"

	"orvia/internal/admin"
	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
)

type Handlers struct {
	Atlas    *Service
	Sessions *auth.Sessions
	Hub      *notify.Hub
}

func (h *Handlers) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/admin/atlas", h.Sessions.Admin(h.get))
	mux.Handle("GET /api/admin/atlas/stream", h.Sessions.Admin(h.stream))
}

// get: over the last `days` days (1–90, default 7).
func (h *Handlers) get(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	p, err := h.Atlas.Picture(r.Context(), u.TenantID, admin.Clamp(r, "days", 7, 1, 90))
	if err != nil {
		return err
	}
	return httpx.OK(w, p)
}

// stream is live activity of the tenant (runs starting, tools called, runs ending) as server-sent events.
func (h *Handlers) stream(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	ctx := r.Context()
	feed := make(chan string, 256)
	off := h.Hub.Subscribe(notify.Activity, func(payload string) {
		tenant, rest := notify.SplitKey(payload)
		if tenant != u.TenantID || rest == "" {
			return
		}
		select {
		case feed <- rest:
		default:
		}
	})
	defer off()
	if err := h.Hub.Ready(ctx); err != nil {
		return nil
	}
	sse := httpx.OpenSSE(w)
	_ = sse.Event("ready", "{}")
	beat := httpx.Heartbeat()
	defer beat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-beat.C:
			if sse.Ping() != nil {
				return nil
			}
		case msg := <-feed:
			if sse.Send([]byte(msg), 0) != nil {
				return nil
			}
		}
	}
}
