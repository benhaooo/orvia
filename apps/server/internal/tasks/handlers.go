package tasks

import (
	"context"
	"net/http"

	"github.com/riverqueue/river"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/queue"
)

// Handlers: the signed-in user's own tasks (/api/tasks; creating one happens in conversation, through the agent's
// tool, with confirmation), and every task of the tenant for admins (/api/admin/tasks), who can pause or delete them.
type Handlers struct {
	Tasks    *Service
	Sessions *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	s := h.Sessions
	mux.Handle("GET /api/tasks", s.Required(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		list, err := h.Tasks.List(r.Context(), u.ID)
		if err != nil {
			return err
		}
		out := make([]View, len(list))
		for i, t := range list {
			out[i] = ViewOf(t, "")
		}
		return httpx.OK(w, out)
	}))
	mux.Handle("PATCH /api/tasks/{id}", s.Required(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		return h.update(w, r, u, false)
	}))
	mux.Handle("DELETE /api/tasks/{id}", s.Required(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		return h.remove(w, r, u, false)
	}))
	mux.Handle("POST /api/tasks/{id}/run", s.Required(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		t, err := h.get(r, u, false)
		if err != nil {
			return err
		}
		if err := h.Tasks.RunNow(r.Context(), t); err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, map[string]bool{"ok": true})
	}))

	mux.Handle("GET /api/admin/tasks", s.Admin(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		list, owners, err := h.Tasks.ListTenant(r.Context(), u.TenantID)
		if err != nil {
			return err
		}
		out := make([]View, len(list))
		for i, t := range list {
			out[i] = ViewOf(t, owners[i])
		}
		return httpx.OK(w, out)
	}))
	mux.Handle("PATCH /api/admin/tasks/{id}", s.Admin(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		return h.update(w, r, u, true)
	}))
	mux.Handle("DELETE /api/admin/tasks/{id}", s.Admin(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		return h.remove(w, r, u, true)
	}))
}

func (h *Handlers) get(r *http.Request, u *auth.User, admin bool) (*Task, error) {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return nil, err
	}
	t, err := h.Tasks.Get(r.Context(), id, u.ID, u.TenantID, admin)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, httpx.NotFound()
	}
	return t, nil
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request, u *auth.User, admin bool) error {
	t, err := h.get(r, u, admin)
	if err != nil {
		return err
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		return err
	}
	if body.Enabled == nil {
		return httpx.BadRequest("Bad Request")
	}
	if err := h.Tasks.SetEnabled(r.Context(), t, *body.Enabled); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request, u *auth.User, admin bool) error {
	t, err := h.get(r, u, admin)
	if err != nil {
		return err
	}
	if err := h.Tasks.Remove(r.Context(), t); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

// TickWorker runs the scheduler's tick.
type TickWorker struct {
	river.WorkerDefaults[queue.TickArgs]
	Tasks *Service
}

func (w *TickWorker) Work(ctx context.Context, _ *river.Job[queue.TickArgs]) error {
	return w.Tasks.Tick(ctx)
}
