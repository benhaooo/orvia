package models

import (
	"net/http"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Models   *Service
	Sessions *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/models", a(h.list))
	mux.Handle("POST /api/admin/model-services", a(h.createService))
	mux.Handle("POST /api/admin/model-services/test", a(h.test))
	mux.Handle("PUT /api/admin/model-services/{id}", a(h.updateService))
	mux.Handle("DELETE /api/admin/model-services/{id}", a(h.deleteService))
	mux.Handle("POST /api/admin/model-services/{id}/models", a(h.createModel))
	mux.Handle("PUT /api/admin/models/{id}", a(h.updateModel))
	mux.Handle("DELETE /api/admin/models/{id}", a(h.deleteModel))
	mux.Handle("PUT /api/admin/models/{id}/default", a(h.setDefault))
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	c, err := h.Models.List(r.Context(), u.TenantID)
	if err != nil {
		return err
	}
	return httpx.OK(w, c)
}

func (h *Handlers) createService(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in ServiceInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	id, err := h.Models.CreateService(r.Context(), u.TenantID, in)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handlers) updateService(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var in ServiceInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := h.Models.UpdateService(r.Context(), u.TenantID, id, in); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) deleteService(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Models.DeleteService(r.Context(), u.TenantID, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) test(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in TestInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.ServiceID != "" && !httpx.IsUUID(in.ServiceID) {
		return httpx.BadRequest("服务不存在")
	}
	res, err := h.Models.Test(r.Context(), u.TenantID, in)
	if err != nil {
		return err
	}
	return httpx.OK(w, res)
}

func (h *Handlers) createModel(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	serviceID, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var in ModelInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	id, err := h.Models.CreateModel(r.Context(), u.TenantID, serviceID, in)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handlers) updateModel(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var in ModelInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := h.Models.UpdateModel(r.Context(), u.TenantID, id, in); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) deleteModel(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Models.DeleteModel(r.Context(), u.TenantID, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) setDefault(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Models.SetDefault(r.Context(), u.TenantID, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}
