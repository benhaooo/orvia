package feishu

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"orvia/internal/auth"
)

// 共用同一回调地址处理飞书 OAuth 流程，同时支持员工通过卡片链接授权工具权限以及网页端登录、关联飞书。
type OAuthHandlers struct {
	Auth     *UserAuth
	Sessions *auth.Sessions
	Feishu   *Service
	// 员工授权工具使用他的飞书身份之后调用，见 runs.Enqueuer.Authorized。
	Authorized func(ctx context.Context, userID, target string) (resumed bool)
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
		h.page(w, http.StatusBadRequest, "info", "链接已失效", "授权链接过期了。回到对话里再问一次，会收到新的链接。")
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (h *OAuthHandlers) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("error") != "" {
		switch h.Auth.Kind(q.Get("state")) {
		case "link":
			http.Redirect(w, r, "/me", http.StatusFound)
			return
		case "login":
			http.Redirect(w, r, "/login?error="+url.QueryEscape("已取消登录。"), http.StatusFound)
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
		if _, ok := errors.AsType[*UserError](err); !ok {
			msg = "飞书没有通过这次授权，请稍后重试。"
			if !strings.HasPrefix(err.Error(), "token:") {
				msg = err.Error()
			}
		}
		switch h.Auth.Kind(state) {
		case "link":
			http.Redirect(w, r, "/me?error="+url.QueryEscape(msg), http.StatusFound)
			return
		case "login":
			http.Redirect(w, r, "/login?error="+url.QueryEscape(msg), http.StatusFound)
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
		if err := h.Sessions.Create(r.Context(), w, res.UserID); err != nil {
			slog.Error("create session", "err", err)
			http.Redirect(w, r, "/login?error="+url.QueryEscape("登录失败，请稍后重试。"), http.StatusFound)
			return
		}
		http.Redirect(w, r, res.Next, http.StatusFound)
		return
	}
	h.page(w, http.StatusOK, "success", "授权成功", AuthorizedText("飞书", h.Authorized(r.Context(), res.UserID, AuthTarget)))
}

func (h *OAuthHandlers) page(w http.ResponseWriter, status int, kind, title, text string) {
	bot, _ := h.Feishu.Current()
	RenderPage(w, status, kind, title, text, bot)
}
