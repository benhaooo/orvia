package sandbox

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/feishu"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Sandbox  *Service
	Sessions *auth.Sessions
	Access   *access.Access
	Feishu   *feishu.Service
	Auth     *feishu.UserAuth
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

	mux.Handle("GET /api/conversations/{id}/files", h.Sessions.Required(h.files))
	mux.Handle("POST /api/conversations/{id}/uploads", h.Sessions.Required(h.upload))
	mux.Handle("GET /api/files/{id}", h.Sessions.Required(h.download))
	mux.Handle("GET /api/files/{id}/preview", h.Sessions.Required(h.preview))
	mux.Handle("GET /api/files/{id}/preview/{page}", h.Sessions.Required(h.previewPage))
	mux.Handle("POST /api/files/{id}/save-to-feishu", h.Sessions.Required(h.saveToFeishu))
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

// FileVersion is one version of a file in a conversation.
type FileVersion struct {
	ID        string    `json:"id"`
	Version   int       `json:"version"`
	Size      int64     `json:"size"`
	Delivered bool      `json:"delivered"`
	RunID     *string   `json:"runId"`
	CreatedAt time.Time `json:"createdAt"`
}

// FileEntry is a file of a conversation: its newest version first.
type FileEntry struct {
	Path     string        `json:"path"`
	Name     string        `json:"name"`
	Source   string        `json:"source"`
	MimeType string        `json:"mimeType"`
	Versions []FileVersion `json:"versions"`
}

func (h *Handlers) files(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	conv, err := h.Access.Conversation(r.Context(), u, id)
	if err != nil {
		return err
	}
	if conv == nil || conv.DeletedAt != nil {
		return httpx.NotFound()
	}
	rows, err := h.Sandbox.q.ConversationFiles(r.Context(), id)
	if err != nil {
		return err
	}
	out := []*FileEntry{}
	byPath := map[string]*FileEntry{}
	for _, f := range rows {
		e := byPath[f.Path]
		if e == nil {
			e = &FileEntry{Path: f.Path, Name: f.Name, Source: f.Source, MimeType: f.MimeType}
			byPath[f.Path] = e
			out = append(out, e)
		}
		e.Versions = append(e.Versions, FileVersion{ID: f.ID, Version: int(f.Version), Size: f.Size, Delivered: f.Delivered, RunID: f.RunID, CreatedAt: f.CreatedAt})
	}
	return httpx.OK(w, out)
}

func (h *Handlers) download(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	f, err := h.Sandbox.q.FileContent(ctx, queryFileContent(id, u.TenantID))
	if err != nil {
		return httpx.NotFound()
	}
	conv, err := h.Access.Conversation(ctx, u, f.ConversationID)
	if err != nil {
		return err
	}
	if conv == nil || conv.DeletedAt != nil {
		return httpx.NotFound()
	}
	_ = h.Sandbox.q.TouchFile(ctx, f.ID)
	disposition := "attachment"
	if r.URL.Query().Get("inline") == "1" && inlineSafe[f.MimeType] {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", f.MimeType)
	w.Header().Set("Content-Length", fmt.Sprint(len(f.Content)))
	w.Header().Set("Content-Disposition", disposition+"; filename*=UTF-8''"+url.PathEscape(f.Name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, err = w.Write(f.Content)
	return err
}

// inlineSafe are types the browser may show in place (never HTML or SVG, which could run script).
var inlineSafe = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "application/pdf": true}

func queryFileContent(id, tenantID string) query.FileContentParams {
	return query.FileContentParams{ID: id, TenantID: tenantID}
}

func (h *Handlers) upload(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	conv, err := h.Access.Conversation(r.Context(), u, id)
	if err != nil {
		return err
	}
	if conv == nil || conv.DeletedAt != nil {
		return httpx.NotFound()
	}
	if conv.Kind == "scheduled" {
		return httpx.BadRequest("定时任务的记录不能发文件")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFile+1<<20)
	file, header, err := r.FormFile("file")
	if err != nil {
		return httpx.BadRequest(fmt.Sprintf("没收到文件，或文件超过 %d MB", maxFile>>20))
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxFile+1))
	if err != nil {
		return err
	}
	f, err := h.Sandbox.Upload(r.Context(), u.TenantID, id, u.ID, header.Filename, data)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, f)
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

// visible reports whether the user may open the conversation (and so its files).
func (h *Handlers) visible(r *http.Request, u *auth.User, conversationID string) error {
	conv, err := h.Access.Conversation(r.Context(), u, conversationID)
	if err != nil {
		return err
	}
	if conv == nil || conv.DeletedAt != nil {
		return httpx.NotFound()
	}
	return nil
}

func (h *Handlers) preview(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	state, err := h.Sandbox.q.FilePreviewState(r.Context(), query.FilePreviewStateParams{ID: id, TenantID: u.TenantID})
	if err != nil {
		return httpx.NotFound()
	}
	if err := h.visible(r, u, state.ConversationID); err != nil {
		return err
	}
	pages, _, err := h.Sandbox.FilePreview(r.Context(), u.TenantID, id)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]int{"pages": pages})
}

func (h *Handlers) previewPage(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var page int
	if _, err := fmt.Sscan(r.PathValue("page"), &page); err != nil || page < 1 {
		return httpx.NotFound()
	}
	state, err := h.Sandbox.q.FilePreviewState(r.Context(), query.FilePreviewStateParams{ID: id, TenantID: u.TenantID})
	if err != nil {
		return httpx.NotFound()
	}
	if err := h.visible(r, u, state.ConversationID); err != nil {
		return err
	}
	img, err := h.Sandbox.PreviewPage(r.Context(), id, page)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, err = w.Write(img)
	return err
}

func (h *Handlers) saveToFeishu(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	f, err := h.Sandbox.q.FileContent(ctx, queryFileContent(id, u.TenantID))
	if err != nil {
		return httpx.NotFound()
	}
	if err := h.visible(r, u, f.ConversationID); err != nil {
		return err
	}
	appID, err := h.Sandbox.q.FirstFeishuAppID(ctx, u.TenantID)
	if err != nil || appID == "" {
		return httpx.BadRequest("还没有接入飞书")
	}
	needsAuth := func(why string) error {
		return httpx.OK(w, map[string]string{"authUrl": h.Auth.Link(u.ID, appID), "reason": why})
	}
	token, err := h.Auth.AccessToken(ctx, u.ID, appID)
	if errors.Is(err, feishu.ErrNeedsAuthorization) {
		return needsAuth("需要先授权 Orvia 使用你的飞书云空间")
	}
	if err != nil {
		return err
	}
	link, err := h.Feishu.SaveToDrive(ctx, appID, token, f.Name, f.Content)
	if code := feishu.Code(err); feishu.UserTokenUnusable[code] {
		_ = h.Auth.Forget(ctx, u.ID, appID, false)
		return needsAuth("需要重新授权，允许 Orvia 把文件存到你的云空间")
	}
	if err != nil {
		return httpx.BadRequest("没能存到飞书云空间：" + err.Error())
	}
	_ = h.Sandbox.q.TouchFile(ctx, id)
	return httpx.OK(w, map[string]string{"url": link})
}
