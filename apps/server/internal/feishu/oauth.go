package feishu

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"orvia/internal/auth"
	"orvia/internal/platform/httpx"
)

// OAuthHandlers serve Feishu OAuth, used two ways with one callback: employees granting tools access (the link in
// a card) and signing in to the web.
type OAuthHandlers struct {
	Auth     *UserAuth
	Sessions *auth.Sessions
	Feishu   *Service
}

func (h *OAuthHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/feishu", h.login)
	mux.Handle("GET /api/auth/me", h.Sessions.Required(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		return httpx.OK(w, u)
	}))
	mux.Handle("POST /api/auth/logout", httpx.Handle(func(w http.ResponseWriter, r *http.Request) error {
		if err := h.Sessions.Destroy(w, r); err != nil {
			return err
		}
		return httpx.OK(w, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("GET /api/feishu/oauth/start", h.start)
	mux.HandleFunc("GET /api/feishu/oauth/callback", h.callback)
}

// login starts web sign-in.
func (h *OAuthHandlers) login(w http.ResponseWriter, r *http.Request) {
	next := r.URL.Query().Get("next")
	if next == "" {
		next = "/"
	}
	u := h.Auth.LoginURL(next)
	if u == "" {
		h.page(w, http.StatusServiceUnavailable, "error", "暂时无法登录", "还没有配置飞书应用，请联系管理员。")
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

// start begins a tools grant (the link in the authorization card).
func (h *OAuthHandlers) start(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("s")
	u := ""
	if state != "" {
		u = h.Auth.AuthorizeURL(state)
	}
	if u == "" {
		h.page(w, http.StatusBadRequest, "info", "链接已失效", "授权链接过期了。回到飞书再问一次，机器人会重新发一个。")
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (h *OAuthHandlers) callback(w http.ResponseWriter, r *http.Request) {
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
	res, err := h.Auth.Complete(r.Context(), code, state)
	if err != nil {
		slog.Warn("oauth callback", "err", err)
		msg := err.Error()
		var ue *UserError
		if !errors.As(err, &ue) {
			msg = "飞书没有通过这次授权，请稍后重试。"
			if !strings.HasPrefix(err.Error(), "token:") {
				msg = err.Error()
			}
		}
		h.page(w, http.StatusBadRequest, "error", "授权失败", msg)
		return
	}
	if res.Login {
		if err := h.Sessions.Create(r.Context(), w, res.UserID, res.TenantID); err != nil {
			slog.Error("create session", "err", err)
			h.page(w, http.StatusInternalServerError, "error", "登录失败", "请稍后重试。")
			return
		}
		http.Redirect(w, r, res.Next, http.StatusFound)
		return
	}
	text := "可以回到飞书继续对话了。"
	if res.Name != "" {
		text = res.Name + "，" + text
	}
	h.page(w, http.StatusOK, "success", "授权成功", text)
}

func (h *OAuthHandlers) page(w http.ResponseWriter, status int, kind, title, text string) {
	RenderPage(w, status, kind, title, text, h.Feishu.FirstApp())
}
