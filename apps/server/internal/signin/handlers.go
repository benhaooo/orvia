package signin

import (
	"log/slog"
	"net"
	"net/http"
	"net/url"

	"orvia/internal/auth"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/httpx"
)

type Handlers struct {
	SignIn   *Service
	Sessions *auth.Sessions
}

func (h *Handlers) Register(mux *http.ServeMux) {
	pub := h.Sessions.Public
	mux.Handle("GET /api/auth/methods", pub(func(w http.ResponseWriter, r *http.Request) error {
		m, err := h.SignIn.Methods(r.Context())
		if err != nil {
			return err
		}
		w.Header().Set("cache-control", "no-store")
		return httpx.OK(w, m)
	}))
	mux.Handle("POST /api/auth/setup", pub(h.setup))
	mux.Handle("POST /api/auth/login", pub(h.login))
	mux.HandleFunc("GET /api/auth/oidc/{id}/start", h.start)
	mux.HandleFunc("GET /api/auth/oidc/callback", h.callback)
	mux.Handle("POST /api/auth/password", h.Sessions.Required(h.changePassword))
	mux.Handle("GET /api/me/account", h.Sessions.Required(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		a, err := h.SignIn.Profile(r.Context(), u)
		if err != nil {
			return err
		}
		return httpx.OK(w, a)
	}))
	mux.Handle("DELETE /api/me/feishu", h.Sessions.Required(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		if err := h.SignIn.UnlinkFeishu(r.Context(), u); err != nil {
			return err
		}
		return httpx.OK(w, map[string]bool{"ok": true})
	}))

	a := h.Sessions.Admin
	mux.Handle("GET /api/admin/sign-in", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		st, err := h.SignIn.Settings(r.Context(), u.TenantID)
		if err != nil {
			return err
		}
		return httpx.OK(w, st)
	}))
	mux.Handle("PUT /api/admin/sign-in", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		var in SettingsInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := h.SignIn.SaveSettings(r.Context(), u.TenantID, in); err != nil {
			return err
		}
		return httpx.OK(w, map[string]bool{"ok": true})
	}))
	mux.Handle("POST /api/admin/sign-in/providers", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		var in ProviderInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		p, err := h.SignIn.CreateProvider(r.Context(), u.TenantID, in)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusCreated, p)
	}))
	mux.Handle("PUT /api/admin/sign-in/providers/{id}", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		id, err := httpx.UUID(r, "id")
		if err != nil {
			return err
		}
		var in ProviderInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		p, err := h.SignIn.UpdateProvider(r.Context(), u.TenantID, id, in)
		if err != nil {
			return err
		}
		return httpx.OK(w, p)
	}))
	mux.Handle("DELETE /api/admin/sign-in/providers/{id}", a(func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		id, err := httpx.UUID(r, "id")
		if err != nil {
			return err
		}
		if err := h.SignIn.DeleteProvider(r.Context(), u.TenantID, id); err != nil {
			return err
		}
		return httpx.OK(w, map[string]bool{"ok": true})
	}))
}

// clientIP is the TCP peer. Forwarded headers are not trusted: without a known proxy in front anyone can set them.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (h *Handlers) setup(w http.ResponseWriter, r *http.Request) error {
	var in SetupInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	acc, err := h.SignIn.Setup(r.Context(), in, clientIP(r))
	if err != nil {
		return err
	}
	if err := h.Sessions.Create(r.Context(), w, acc.UserID, acc.TenantID); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	acc, err := h.SignIn.Login(r.Context(), in.Email, in.Password, clientIP(r))
	if err != nil {
		return err
	}
	if err := h.Sessions.Create(r.Context(), w, acc.UserID, acc.TenantID); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) changePassword(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var in struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if err := h.SignIn.ChangePassword(r.Context(), u.TenantID, u.ID, in.Current, in.Password); err != nil {
		return err
	}
	if err := h.Sessions.EndOthers(r.Context(), u.ID, r); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) start(w http.ResponseWriter, r *http.Request) {
	to, err := h.SignIn.Start(w, r, r.PathValue("id"), r.URL.Query().Get("next"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	http.Redirect(w, r, to, http.StatusFound)
}

func (h *Handlers) callback(w http.ResponseWriter, r *http.Request) {
	acc, next, err := h.SignIn.Callback(w, r)
	if err == nil {
		err = h.Sessions.Create(r.Context(), w, acc.UserID, acc.TenantID)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	http.Redirect(w, r, next, http.StatusFound)
}

// fail goes back to the login page with the reason. The error parameter also stops the page from sending the
// browser straight back to the provider, which would loop.
func (h *Handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	msg := "登录失败，请稍后重试。"
	if ae, ok := apperr.As(err); ok {
		msg = ae.Msg
	} else {
		slog.Error("oidc sign-in", "path", r.URL.Path, "err", err)
	}
	http.Redirect(w, r, "/login?error="+url.QueryEscape(msg), http.StatusFound)
}
