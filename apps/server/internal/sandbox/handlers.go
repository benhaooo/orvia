package sandbox

import (
	"fmt"
	"io"
	"net/http"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Sandbox  *Service
	Sessions *auth.Sessions
	Access   *access.Access
}

func (h *Handlers) Register(mux *http.ServeMux) {
	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/sandbox", a(h.overview))
	mux.Handle("PUT /api/admin/sandbox", a(h.save))
	mux.Handle("POST /api/admin/sandbox/test", a(h.test))
	mux.Handle("DELETE /api/admin/sandbox/{conversationId}", a(h.destroy))
	mux.Handle("GET /api/admin/sandbox/templates", a(h.templates))
	mux.Handle("PUT /api/admin/sandbox/specs", a(h.saveSpecs))

	mux.Handle("GET /api/admin/skills", a(h.skills))
	mux.Handle("GET /api/admin/skills/recommended", a(h.recommendedSkills))
	mux.Handle("POST /api/admin/skills/preview", a(h.previewSkills))
	mux.Handle("POST /api/admin/skills/install", a(h.install))
	mux.Handle("POST /api/admin/skills/upload", a(h.uploadSkills))
	mux.Handle("PUT /api/admin/skills/{id}", a(h.setSkill))
	mux.Handle("POST /api/admin/skills/{id}/update", a(h.updateSkill))
	mux.Handle("DELETE /api/admin/skills/{id}", a(h.deleteSkill))
	mux.Handle("GET /api/admin/skills/by-name/{name}", a(h.skillDetail))
	mux.Handle("GET /api/admin/skills/by-name/{name}/file", a(h.skillFile))
	mux.Handle("PUT /api/admin/skills/by-name/{name}/agents", a(h.setSkillAgents))
	mux.Handle("PUT /api/admin/skills/by-name/{name}/profile", a(h.setProfile))
	mux.Handle("POST /api/admin/skills/by-name/{name}/profile/rewrite", a(h.rewriteProfile))

}

func (h *Handlers) overview(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	o, err := h.Sandbox.Overview(r.Context(), u.TenantID)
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
	st, err := h.Sandbox.Save(r.Context(), u.TenantID, in)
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
	if err := h.Sandbox.Test(r.Context(), u.TenantID, in); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) destroy(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "conversationId")
	if err != nil {
		return err
	}
	if err := h.Sandbox.Destroy(r.Context(), u.TenantID, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) templates(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Sandbox.Templates(r.Context(), u.TenantID)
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
	st, err := h.Sandbox.SaveSpecs(r.Context(), u.TenantID, in)
	if err != nil {
		return err
	}
	return httpx.OK(w, st)
}

func (h *Handlers) skillDetail(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	d, err := h.Sandbox.SkillDetail(r.Context(), u.TenantID, r.PathValue("name"))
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
	p, err := h.Sandbox.SetProfile(r.Context(), u.TenantID, r.PathValue("name"), in)
	if err != nil {
		return err
	}
	return httpx.OK(w, p)
}

func (h *Handlers) rewriteProfile(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	p, err := h.Sandbox.RewriteProfile(r.Context(), u.TenantID, r.PathValue("name"))
	if err != nil {
		return err
	}
	return httpx.OK(w, p)
}

func (h *Handlers) skillFile(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	f, err := h.Sandbox.SkillFile(r.Context(), u.TenantID, r.PathValue("name"), r.URL.Query().Get("path"))
	if err != nil {
		return err
	}
	return httpx.OK(w, f)
}

func (h *Handlers) setSkillAgents(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in struct {
		AgentIDs []string `json:"agentIds"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := h.Sandbox.SetSkillAgents(r.Context(), u.TenantID, r.PathValue("name"), in.AgentIDs); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) skills(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Sandbox.Skills(r.Context(), u.TenantID)
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

type sourceInput struct {
	Source string   `json:"source"`
	Names  []string `json:"names"`
}

func (h *Handlers) previewSkills(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in sourceInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	found, err := h.Sandbox.PreviewSkills(r.Context(), u.TenantID, in.Source)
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
	found, err := h.Sandbox.Install(r.Context(), u.TenantID, u.ID, in.Source, in.Names)
	if err != nil {
		return err
	}
	return httpx.OK(w, found)
}

func (h *Handlers) uploadSkills(w http.ResponseWriter, r *http.Request, u *auth.User) error {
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
	found, err := h.Sandbox.InstallZip(r.Context(), u.TenantID, u.ID, header.Filename, data)
	if err != nil {
		return err
	}
	return httpx.OK(w, found)
}

func (h *Handlers) recommendedSkills(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Sandbox.RecommendedSkills(r.Context(), u.TenantID)
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

func (h *Handlers) setSkill(w http.ResponseWriter, r *http.Request, u *auth.User) error {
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
	if err := h.Sandbox.SetSkillEnabled(r.Context(), u.TenantID, id, in.Enabled); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) updateSkill(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	found, err := h.Sandbox.Update(r.Context(), u.TenantID, u.ID, id)
	if err != nil {
		return err
	}
	return httpx.OK(w, found)
}

func (h *Handlers) deleteSkill(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Sandbox.DeleteSkill(r.Context(), u.TenantID, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}
