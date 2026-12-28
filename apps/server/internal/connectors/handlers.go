package connectors

import (
	"context"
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
	// 员工授权一个连接器之后调用，见 runs.Enqueuer.Authorized。
	Authorized func(ctx context.Context, userID, target string) (resumed bool)
}

func (h *Handlers) Register(mux *http.ServeMux) {
	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/connectors", a(h.list))
	mux.Handle("GET /api/admin/connectors/templates", a(func(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
		return httpx.OK(w, Templates)
	}))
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
	list, err := h.Connectors.List(r.Context())
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in Input
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	v, err := h.Connectors.Create(r.Context(), in)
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
	d, err := h.Connectors.Detail(r.Context(), id)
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
	d, err := h.Connectors.Update(r.Context(), id, in)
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
	if err := h.Connectors.Delete(r.Context(), id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) test(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	res, err := h.Connectors.Test(r.Context(), id, h.Connectors.PersonOf(r.Context(), u.ID, u.Name))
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
	d, err := h.Connectors.UpdateTools(r.Context(), id, in.Tools)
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

// start 处理授权卡片里的授权链接，仅限链接对应的员工本人使用；未登录时先引导飞书登录再跳回继续。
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
		http.Redirect(w, r, "/login?next="+url.QueryEscape("/api/connectors/oauth/start?s="+url.QueryEscape(s)), http.StatusFound)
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
	if e := q.Get("error"); e != "" {
		connectorID, _, _ := h.Connectors.VerifyStart(q.Get("state"))
		slog.Warn("connector authorization refused", "connector", connectorID, "error", cutRunes(e, 100), "description", cutRunes(q.Get("error_description"), 300))
		h.refused(w, e)
		return
	}
	code, state := q.Get("code"), q.Get("state")
	if code == "" || state == "" {
		h.page(w, http.StatusBadRequest, "error", "授权失败", "缺少参数，请重新发起。")
		return
	}
	me, err := h.Sessions.User(r)
	if err != nil {
		h.page(w, http.StatusInternalServerError, "error", "出错了", "请稍后重试。")
		return
	}
	c, err := h.Connectors.CompleteAuthorization(r.Context(), me, code, state)
	if err != nil {
		slog.Warn("connector oauth callback", "err", err)
		h.page(w, http.StatusBadRequest, "error", "授权失败", err.Error())
		return
	}
	h.page(w, http.StatusOK, "success", "授权成功", feishu.AuthorizedText(c.Name, h.Authorized(r.Context(), me.ID, c.ID)))
}

// refused 说明授权服务器为什么没有通过授权，code 是它返回的 OAuth 错误码（RFC 6749 4.1.2.1）。
// 员工自己点取消，和他在对方系统里没有账号或权限，返回的都是 access_denied，分不开，所以两种情况都写。
func (h *Handlers) refused(w http.ResponseWriter, code string) {
	switch code {
	case "access_denied":
		h.page(w, http.StatusOK, "info", "没有完成授权", "如果是你自己取消的，需要时可以再来。如果你没有取消，可能是你在这个系统里没有账号或权限，请联系管理员。")
	case "server_error", "temporarily_unavailable":
		h.page(w, http.StatusBadGateway, "error", "暂时无法授权", "对方系统暂时出错了，请稍后重试。")
	default:
		h.page(w, http.StatusBadGateway, "error", "授权失败", "对方系统没有通过这次授权，请联系管理员检查连接器的配置。")
	}
}

func (h *Handlers) page(w http.ResponseWriter, status int, kind, title, text string) {
	bot, _ := h.Feishu.Current()
	feishu.RenderPage(w, status, kind, title, text, bot)
}
