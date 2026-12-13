package files

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/feishu"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Files    *Service
	Sessions *auth.Sessions
	Access   *access.Access
	Feishu   *feishu.Service
	Auth     *feishu.UserAuth
}

func (h *Handlers) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/conversations/{id}/files", h.Sessions.Required(h.files))
	mux.Handle("POST /api/conversations/{id}/uploads", h.Sessions.Required(h.upload))
	mux.Handle("GET /api/files/{id}", h.Sessions.Required(h.download))
	mux.Handle("POST /api/files/{id}/save-to-feishu", h.Sessions.Required(h.saveToFeishu))
	mux.Handle("GET /api/files/{id}/preview", h.Sessions.Required(h.previewState))
	mux.Handle("GET /api/files/{id}/preview/content", h.Sessions.Required(h.previewContent))
}

type FileVersion struct {
	ID        string    `json:"id"`
	Version   int       `json:"version"`
	Size      int64     `json:"size"`
	Delivered bool      `json:"delivered"`
	RunID     *string   `json:"runId"`
	CreatedAt time.Time `json:"createdAt"`
}

type FileEntry struct {
	Path     string        `json:"path"`
	Name     string        `json:"name"`
	Source   string        `json:"source"`
	MimeType string        `json:"mimeType"`
	Preview  PreviewKind   `json:"preview"`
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
	rows, err := h.Files.q.ConversationFiles(r.Context(), id)
	if err != nil {
		return err
	}
	out := []*FileEntry{}
	byPath := map[string]*FileEntry{}
	for _, f := range rows {
		e := byPath[f.Path]
		if e == nil {
			e = &FileEntry{Path: f.Path, Name: f.Name, Source: f.Source, MimeType: f.MimeType, Preview: PreviewOf(f.Name, f.Size)}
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
	f, err := h.Files.q.FileContent(ctx, query.FileContentParams{ID: id, TenantID: u.TenantID})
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
	_ = h.Files.q.TouchFile(ctx, f.ID)
	disposition := "attachment"
	if r.URL.Query().Get("inline") == "1" && inlineSafe[f.MimeType] {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", f.MimeType)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Content)))
	w.Header().Set("Content-Disposition", disposition+"; filename*=UTF-8''"+url.PathEscape(f.Name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, err = w.Write(f.Content)
	return err
}

// inlineSafe 允许浏览器内联展示的 MIME 类型（绝不放行 HTML 或 SVG，防止执行内嵌脚本）。
var inlineSafe = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "application/pdf": true}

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
	r.Body = http.MaxBytesReader(w, r.Body, MaxSize+1<<20)
	file, header, err := r.FormFile("file")
	if err != nil {
		return httpx.BadRequest(fmt.Sprintf("没收到文件，或文件超过 %d MB", MaxSize>>20))
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, MaxSize+1))
	if err != nil {
		return err
	}
	f, err := h.Files.Upload(r.Context(), Scope{TenantID: u.TenantID, ConversationID: id, UserID: u.ID}, header.Filename, data)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, f)
}

func (h *Handlers) saveToFeishu(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	f, err := h.Files.q.FileContent(ctx, query.FileContentParams{ID: id, TenantID: u.TenantID})
	if err != nil {
		return httpx.NotFound()
	}
	if err := h.visible(r, u, f.ConversationID); err != nil {
		return err
	}
	appID, err := h.Files.q.FirstFeishuAppID(ctx, u.TenantID)
	if err != nil || appID == "" {
		return httpx.BadRequest("还没有接入飞书")
	}
	on, err := h.Files.q.EnabledPackTools(ctx, query.EnabledPackToolsParams{TenantID: u.TenantID, Kind: feishu.PackKind})
	if err != nil {
		return err
	}
	if !slices.Contains(on, "save_to_feishu") {
		return httpx.BadRequest("管理员没有开启「存到云空间」")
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
		if code == feishu.CodeScopeMissing {
			return needsAuth("需要补授权一次，允许 Orvia 把文件存到你的云空间")
		}
		_ = h.Auth.Forget(ctx, u.ID, appID, false)
		return needsAuth("飞书授权已失效，需要重新授权")
	}
	if err != nil {
		return httpx.BadRequest("没能存到飞书云空间：" + err.Error())
	}
	_ = h.Files.q.TouchFile(ctx, id)
	return httpx.OK(w, map[string]string{"url": link})
}

func (h *Handlers) previewState(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	f, err := h.previewFile(r, u)
	if err != nil {
		return err
	}
	st, err := h.Files.PreviewState(r.Context(), u.TenantID, f)
	if err != nil {
		return err
	}
	return httpx.OK(w, st)
}

func (h *Handlers) previewContent(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	f, err := h.previewFile(r, u)
	if err != nil {
		return err
	}
	c, err := h.Files.PreviewContent(r.Context(), u.TenantID, f)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", c.Type)
	w.Header().Set("Content-Length", strconv.Itoa(len(c.Body)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	// 每个文件版本的 ID 不同、内容不变，浏览器可以缓存一天。
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, err = w.Write(c.Body)
	return err
}

func (h *Handlers) previewFile(r *http.Request, u *auth.User) (query.PreviewFileRow, error) {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return query.PreviewFileRow{}, err
	}
	f, err := h.Files.PreviewFile(r.Context(), u.TenantID, id)
	if err != nil {
		return f, err
	}
	return f, h.visible(r, u, f.ConversationID)
}

// visible 确认当前成员能看到这个会话；看不到时按不存在处理。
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
