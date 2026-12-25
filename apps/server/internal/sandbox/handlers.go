package sandbox

import (
	"net/http"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Sandbox  *Service
	Sessions *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/sandbox", a(h.overview))
	mux.Handle("PUT /api/admin/sandbox", a(h.save))
	mux.Handle("POST /api/admin/sandbox/test", a(h.test))
	mux.Handle("DELETE /api/admin/sandbox/{conversationId}", a(h.destroy))
	mux.Handle("GET /api/admin/sandbox/templates", a(h.templates))
	mux.Handle("PUT /api/admin/sandbox/specs", a(h.saveSpecs))
}

func (h *Handlers) overview(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	o, err := h.Sandbox.Overview(r.Context())
	if err != nil {
		return err
	}
	return httpx.OK(w, o)
}

func (h *Handlers) save(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	st, err := h.Sandbox.Save(r.Context(), in)
	if err != nil {
		return err
	}
	return httpx.OK(w, st)
}

func (h *Handlers) test(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := h.Sandbox.Test(r.Context(), in); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) destroy(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "conversationId")
	if err != nil {
		return err
	}
	if err := h.Sandbox.Destroy(r.Context(), id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) templates(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Sandbox.Templates(r.Context())
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

func (h *Handlers) saveSpecs(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in SpecsInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	st, err := h.Sandbox.SaveSpecs(r.Context(), in)
	if err != nil {
		return err
	}
	return httpx.OK(w, st)
}
