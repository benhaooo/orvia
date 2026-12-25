package admin

import (
	"net/http"
	"strconv"
	"time"

	"orvia/internal/auth"
	"orvia/internal/platform/apperr"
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
		c, err := h.Admin.Tools(r.Context())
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

// Clamp 从查询参数读取整数并限制在 [lo, hi] 范围内；缺失或为 0 时回退为 def。
func Clamp(r *http.Request, name string, def, lo, hi int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n == 0 {
		n = def
	}
	return max(lo, min(hi, n))
}

func (h *Handlers) overview(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	o, err := h.Admin.Overview(r.Context(), Clamp(r, "days", 30, 1, 365))
	if err != nil {
		return err
	}
	return httpx.OK(w, o)
}

func (h *Handlers) listAgents(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Admin.Agents(r.Context())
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
	a, err := h.Admin.CreateAgent(r.Context(), in)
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
	a, err := h.Admin.UpdateAgent(r.Context(), id, in)
	if err != nil {
		return err
	}
	return httpx.OK(w, a)
}

func (h *Handlers) audit(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	q := r.URL.Query()
	f := AuditFilter{
		Tool: q.Get("tool"), Feishu: q.Get("feishu") == "1", Computer: q.Get("computer") == "1", ConnectorID: q.Get("connector"),
		Limit: Clamp(r, "limit", 50, 1, 200),
	}
	if f.ConnectorID != "" && !httpx.IsUUID(f.ConnectorID) {
		return apperr.Invalidf("连接器不存在")
	}
	if before := q.Get("before"); before != "" {
		if t, err := time.Parse(time.RFC3339Nano, before); err == nil {
			f.Before = &t
		}
	}
	raw, err := h.Admin.Audit(r.Context(), f)
	if err != nil {
		return err
	}
	return httpx.RawJSON(w, raw)
}

func (h *Handlers) members(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	raw, err := h.Admin.Members(r.Context())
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
	if err := h.Admin.UpdateMember(r.Context(), me.ID, id, b.Role, b.Status); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) createAccount(w http.ResponseWriter, r *http.Request, me *auth.User) error {
	var in AccountInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	id, err := h.Admin.CreateAccount(r.Context(), in)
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
	changed, err := h.Admin.SetAccount(r.Context(), id, b.Email, b.Password)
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
	if err := h.Admin.RemovePassword(r.Context(), id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}
