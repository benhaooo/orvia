package skills

import (
	"fmt"
	"io"
	"net/http"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Skills   *Service
	Sessions *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/skills", a(h.list))
	mux.Handle("GET /api/admin/skills/recommended", a(h.recommended))
	mux.Handle("POST /api/admin/skills/preview", a(h.preview))
	mux.Handle("POST /api/admin/skills/install", a(h.install))
	mux.Handle("POST /api/admin/skills/upload", a(h.upload))
	mux.Handle("PUT /api/admin/skills/{id}", a(h.setEnabled))
	mux.Handle("POST /api/admin/skills/{id}/update", a(h.update))
	mux.Handle("DELETE /api/admin/skills/{id}", a(h.delete))
	mux.Handle("GET /api/admin/skills/by-name/{name}", a(h.detail))
	mux.Handle("GET /api/admin/skills/by-name/{name}/file", a(h.file))
	mux.Handle("PUT /api/admin/skills/by-name/{name}/agents", a(h.setAgents))
	mux.Handle("PUT /api/admin/skills/by-name/{name}/profile", a(h.setProfile))
	mux.Handle("POST /api/admin/skills/by-name/{name}/profile/rewrite", a(h.rewriteProfile))
}

func (h *Handlers) detail(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	d, err := h.Skills.Detail(r.Context(), r.PathValue("name"))
	if err != nil {
		return err
	}
	return httpx.OK(w, d)
}

func (h *Handlers) setProfile(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in Profile
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	p, err := h.Skills.SetProfile(r.Context(), r.PathValue("name"), in)
	if err != nil {
		return err
	}
	return httpx.OK(w, p)
}

func (h *Handlers) rewriteProfile(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	p, err := h.Skills.RewriteProfile(r.Context(), r.PathValue("name"))
	if err != nil {
		return err
	}
	return httpx.OK(w, p)
}

func (h *Handlers) file(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	f, err := h.Skills.File(r.Context(), r.PathValue("name"), r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	return httpx.OK(w, f)
}

func (h *Handlers) setAgents(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in struct {
		AgentIDs []string `json:"agentIds"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := h.Skills.SetAgents(r.Context(), r.PathValue("name"), in.AgentIDs); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Skills.List(r.Context())
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

type sourceInput struct {
	Source string   `json:"source"`
	Names  []string `json:"names"`
}

func (h *Handlers) preview(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in sourceInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	found, err := h.Skills.Preview(r.Context(), in.Source)
	if err != nil {
		return err
	}
	return httpx.OK(w, found)
}

func (h *Handlers) install(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in sourceInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	found, err := h.Skills.Install(r.Context(), u.ID, in.Source, in.Names)
	if err != nil {
		return err
	}
	return httpx.OK(w, found)
}

func (h *Handlers) upload(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRepoSize+1<<20)
	file, header, err := r.FormFile("file")
	if err != nil {
		return httpx.BadRequest(fmt.Sprintf("没收到文件，或文件超过 %d MB", maxRepoSize>>20))
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	found, err := h.Skills.InstallZip(r.Context(), u.ID, header.Filename, data)
	if err != nil {
		return err
	}
	return httpx.OK(w, found)
}

func (h *Handlers) recommended(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Skills.Recommended(r.Context())
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

func (h *Handlers) setEnabled(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := h.Skills.SetEnabled(r.Context(), id, in.Enabled); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	found, err := h.Skills.Update(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	return httpx.OK(w, found)
}

func (h *Handlers) delete(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Skills.Delete(r.Context(), id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}
