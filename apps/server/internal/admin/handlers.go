package admin

import (
	"net/http"
	"strconv"
	"time"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Admin    *Service
	Sessions *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/overview", a(h.overview))
	mux.Handle("GET /api/admin/tools", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		c, err := h.Admin.Tools(r.Context(), u.TenantID)
		if err != nil {
			return err
		}
		return httpx.OK(w, c)
	}))
	mux.Handle("GET /api/admin/agents", a(h.listAgents))
	mux.Handle("POST /api/admin/agents", a(h.createAgent))
	mux.Handle("PUT /api/admin/agents/{id}", a(h.updateAgent))
	mux.Handle("GET /api/admin/audit", a(h.audit))
	mux.Handle("GET /api/admin/users", a(h.members))
	mux.Handle("PUT /api/admin/users/{id}", a(h.updateMember))
	mux.Handle("POST /api/admin/users", a(h.createAccount))
	mux.Handle("PUT /api/admin/users/{id}/account", a(h.setAccount))
	mux.Handle("DELETE /api/admin/users/{id}/password", a(h.removePassword))
}

// Clamp reads an integer query parameter within [lo, hi]; missing or 0 means def.
func Clamp(r *http.Request, name string, def, lo, hi int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n == 0 {
		n = def
	}
	return max(lo, min(hi, n))
}

func (h *Handlers) overview(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	o, err := h.Admin.Overview(r.Context(), u.TenantID, Clamp(r, "days", 30, 1, 365))
	if err != nil {
		return err
	}
	return httpx.OK(w, o)
}

func (h *Handlers) listAgents(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Admin.Agents(r.Context(), u.TenantID)
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

func (h *Handlers) createAgent(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in AgentInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	a, err := h.Admin.CreateAgent(r.Context(), u.TenantID, in)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, a)
}

func (h *Handlers) updateAgent(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var in AgentInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	a, err := h.Admin.UpdateAgent(r.Context(), u.TenantID, id, in)
	if err != nil {
		return err
	}
	return httpx.OK(w, a)
}

func (h *Handlers) audit(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	f := AuditFilter{Tool: r.URL.Query().Get("tool"), Connector: r.URL.Query().Get("connector"), Limit: Clamp(r, "limit", 50, 1, 200)}
	if before := r.URL.Query().Get("before"); before != "" {
		if t, err := time.Parse(time.RFC3339Nano, before); err == nil {
			f.Before = &t
		}
	}
	rows, err := h.Admin.Audit(r.Context(), u.TenantID, f)
	if err != nil {
		return err
	}
	return httpx.OK(w, rows)
}

func (h *Handlers) members(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	raw, err := h.Admin.Members(r.Context(), u.TenantID)
	if err != nil {
		return err
	}
	return httpx.RawJSON(w, raw)
}

func (h *Handlers) updateMember(w http.ResponseWriter, r *http.Request, me *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var b struct {
		Role   *string `json:"role"`
		Status *string `json:"status"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	if err := h.Admin.UpdateMember(r.Context(), me.TenantID, me.ID, id, b.Role, b.Status); err != nil {
		return err
	}
	// Signing in already refuses disabled people; ending their sessions keeps re-enabling from reviving them.
	if b.Status != nil && *b.Status == "disabled" {
		if err := h.Sessions.EndOthers(r.Context(), id, nil); err != nil {
			return err
		}
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) createAccount(w http.ResponseWriter, r *http.Request, me *auth.User) error {
	var in AccountInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	id, err := h.Admin.CreateAccount(r.Context(), me.TenantID, in)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handlers) setAccount(w http.ResponseWriter, r *http.Request, me *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var b struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	changed, err := h.Admin.SetAccount(r.Context(), me.TenantID, id, b.Email, b.Password)
	if err != nil {
		return err
	}
	if changed {
		keep := r
		if id != me.ID {
			keep = nil
		}
		if err := h.Sessions.EndOthers(r.Context(), id, keep); err != nil {
			return err
		}
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) removePassword(w http.ResponseWriter, r *http.Request, me *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Admin.RemovePassword(r.Context(), me.TenantID, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}
