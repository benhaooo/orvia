package integrations

import (
	"net/http"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Integrations *Service
	Sessions     *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/integrations", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		list, err := h.Integrations.List(r.Context(), u.TenantID)
		if err != nil {
			return err
		}
		return httpx.OK(w, list)
	}))
	mux.Handle("GET /api/admin/integrations/feishu", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		d, err := h.Integrations.Feishu(r.Context(), u.TenantID)
		if err != nil {
			return err
		}
		return httpx.OK(w, d)
	}))
	// Check credentials without saving.
	mux.Handle("POST /api/admin/integrations/feishu/test", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		var in ConfigInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		res, err := h.Integrations.Test(r.Context(), u.TenantID, in)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, res)
	}))
	// Connect Feishu, or change its configuration (any subset of the fields).
	mux.Handle("PUT /api/admin/integrations/feishu", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		var in ConfigInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		d, err := h.Integrations.Save(r.Context(), u.TenantID, in)
		if err != nil {
			return err
		}
		return httpx.OK(w, d)
	}))
}
