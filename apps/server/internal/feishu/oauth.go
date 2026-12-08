package feishu

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"orvia/internal/auth"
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
	mux.Handle("GET /api/me/feishu/link", h.Sessions.Required(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		to := h.Auth.LinkURL(r.Context(), u.ID)
		if to == "" {
			to = "/me?error=" + url.QueryEscape("还没有接入飞书。")
		}
		http.Redirect(w, r, to, http.StatusFound)
		return nil
	}))
	mux.HandleFunc("GET /api/feishu/oauth/start", h.start)
	mux.HandleFunc("GET /api/feishu/oauth/callback", h.callback)
}

func (h *OAuthHandlers) login(w http.ResponseWriter, r *http.Request) {
	next := r.URL.Query().Get("next")
	if next == "" {
		next = "/"
	}
	u := h.Auth.LoginURL(r.Context(), next)
	if u == "" {
		h.page(w, http.StatusServiceUnavailable, "error", "暂时无法登录", "还没有配置飞书应用，请联系管理员。")
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (h *OAuthHandlers) start(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("s")
	u := ""
	if state != "" {
		u = h.Auth.AuthorizeURL(r.Context(), state)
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
		if h.Auth.Kind(q.Get("state")) == "link" {
			http.Redirect(w, r, "/me", http.StatusFound)
			return
		}
		h.page(w, http.StatusOK, "info", "已取消授权", "没关系，需要时可以再来。")
		return
	}
	code, state := q.Get("code"), q.Get("state")
	if code == "" || state == "" {
		h.page(w, http.StatusBadRequest, "error", "授权失败", "缺少参数，请重新发起。")
		return
	}
	signedIn := ""
	if me, err := h.Sessions.User(r); err == nil && me != nil {
		signedIn = me.ID
	}
	res, err := h.Auth.Complete(r.Context(), code, state, signedIn)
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
		if h.Auth.Kind(state) == "link" {
			http.Redirect(w, r, "/me?error="+url.QueryEscape(msg), http.StatusFound)
			return
		}
		h.page(w, http.StatusBadRequest, "error", "授权失败", msg)
		return
	}
	if res.Linked {
		http.Redirect(w, r, "/me?linked=feishu", http.StatusFound)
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
