package connectors

import (
	"log/slog"
	"net/http"
	"net/url"

	"orvia/internal/auth"
	"orvia/internal/feishu"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	Connectors *Service
	Sessions   *auth.Sessions
	Feishu     *feishu.Service
}

func (h *Handlers) Register(mux *http.ServeMux) {
	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/connectors", a(h.list))
	mux.Handle("GET /api/admin/connectors/templates", a(func(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
		return httpx.OK(w, Templates)
	}))
	mux.Handle("GET /api/admin/connectors/departments", a(h.departments))
	mux.Handle("POST /api/admin/connectors", a(h.create))
	mux.Handle("GET /api/admin/connectors/{id}", a(h.detail))
	mux.Handle("PUT /api/admin/connectors/{id}", a(h.update))
	mux.Handle("DELETE /api/admin/connectors/{id}", a(h.remove))
	mux.Handle("POST /api/admin/connectors/{id}/test", a(h.test))
	mux.Handle("PUT /api/admin/connectors/{id}/tools", a(h.tools))

	mux.Handle("GET /api/me/connectors", h.Sessions.Required(h.grants))
	mux.Handle("DELETE /api/me/connectors/{id}", h.Sessions.Required(h.revoke))

	mux.HandleFunc("GET /api/connectors/oauth/start", h.start)
	mux.HandleFunc("GET /api/connectors/oauth/callback", h.callback)
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Connectors.List(r.Context(), u.TenantID)
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

func (h *Handlers) departments(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
	d, err := h.Connectors.Departments(r.Context())
	if err != nil {
		return err
	}
	return httpx.OK(w, d)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	v, err := h.Connectors.Create(r.Context(), u.TenantID, in)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, v)
}

func (h *Handlers) detail(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	d, err := h.Connectors.Detail(r.Context(), u.TenantID, id)
	if err != nil {
		return err
	}
	return httpx.OK(w, d)
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	d, err := h.Connectors.Update(r.Context(), u.TenantID, id, in)
	if err != nil {
		return err
	}
	return httpx.OK(w, d)
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Connectors.Delete(r.Context(), u.TenantID, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) test(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	res, err := h.Connectors.Test(r.Context(), u.TenantID, id, h.Connectors.PersonOf(r.Context(), u.TenantID, u.ID, u.Name))
	if err != nil {
		return err
	}
	return httpx.OK(w, res)
}

func (h *Handlers) tools(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Tools []ToolUpdate `json:"tools"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	d, err := h.Connectors.UpdateTools(r.Context(), u.TenantID, id, in.Tools)
	if err != nil {
		return err
	}
	return httpx.OK(w, d)
}

func (h *Handlers) grants(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	g, err := h.Connectors.Grants(r.Context(), u.ID)
	if err != nil {
		return err
	}
	return httpx.OK(w, g)
}

func (h *Handlers) revoke(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Connectors.Revoke(r.Context(), u.ID, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

// start begins an employee's authorization (the link in the card). Only the employee it was made for may use it:
// someone not signed in signs in with Feishu first, then comes back here.
func (h *Handlers) start(w http.ResponseWriter, r *http.Request) {
	s := r.URL.Query().Get("s")
	connectorID, userID, ok := h.Connectors.VerifyStart(s)
	if !ok {
		h.page(w, http.StatusBadRequest, "info", "链接已失效", "授权链接过期了。回到对话里再问一次，会收到新的链接。")
		return
	}
	me, err := h.Sessions.User(r)
	if err != nil {
		h.page(w, http.StatusInternalServerError, "error", "出错了", "请稍后重试。")
		return
	}
	if me == nil {
		http.Redirect(w, r, "/api/auth/feishu?next="+url.QueryEscape("/api/connectors/oauth/start?s="+url.QueryEscape(s)), http.StatusFound)
		return
	}
	if me.ID != userID {
		h.page(w, http.StatusForbidden, "error", "不能使用这个链接", "这个授权链接不是发给你的，请让智能体重新发一个。")
		return
	}
	u, err := h.Connectors.AuthorizeURL(r.Context(), connectorID, userID)
	if err != nil {
		slog.Warn("connector authorize", "connector", connectorID, "err", err)
		h.page(w, http.StatusBadGateway, "error", "暂时无法授权", err.Error())
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (h *Handlers) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("error") != "" {
		h.page(w, http.StatusOK, "info", "已取消授权", "没关系，需要时可以再来。")
		return
	}
	code, state := q.Get("code"), q.Get("state")
	if code == "" || state == "" {
		h.page(w, http.StatusBadRequest, "error", "授权失败", "缺少参数，请重新发起。")
		return
	}
	name, err := h.Connectors.CompleteAuthorization(r.Context(), code, state)
	if err != nil {
		slog.Warn("connector oauth callback", "err", err)
		h.page(w, http.StatusBadRequest, "error", "授权失败", err.Error())
		return
	}
	h.page(w, http.StatusOK, "success", "授权成功", "已授权「"+name+"」。可以回到对话里继续了，这个页面可以关掉。")
}

func (h *Handlers) page(w http.ResponseWriter, status int, kind, title, text string) {
	feishu.RenderPage(w, status, kind, title, text, h.Feishu.FirstApp())
}
