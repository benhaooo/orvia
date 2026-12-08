// Package auth is web sign-in: a random token in an httpOnly cookie (only its hash in the database), and the
// checks every API handler wraps itself in.
package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
)

const (
	Cookie      = "orvia_sid"
	sessionDays = 30
)

type User struct {
	ID          string  `json:"id"`
	TenantID    string  `json:"-"`
	Name        string  `json:"name"`
	AvatarURL   *string `json:"avatarUrl"`
	Role        string  `json:"role"`
	Email       *string `json:"email"`
	HasPassword bool    `json:"hasPassword"`
}

type Sessions struct {
	q         *query.Queries
	publicURL string
}

func New(pool *db.Pool, publicURL string) *Sessions {
	return &Sessions{q: query.New(pool), publicURL: publicURL}
}

func (s *Sessions) Create(ctx context.Context, w http.ResponseWriter, userID, tenantID string) error {
	token := crypto.RandomToken()
	expires := time.Now().Add(sessionDays * 24 * time.Hour)
	if err := s.q.CreateSession(ctx, query.CreateSessionParams{TenantID: tenantID, UserID: userID, TokenHash: crypto.SHA256Hex(token), ExpiresAt: expires}); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: Cookie, Value: url.QueryEscape(token), Path: "/", Expires: expires, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.publicURL, "https://"),
	})
	return nil
}

func (s *Sessions) User(r *http.Request) (*User, error) {
	token := cookie(r)
	if token == "" {
		return nil, nil
	}
	row, err := s.q.SessionUser(r.Context(), crypto.SHA256Hex(token))
	if db.NoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &User{ID: row.ID, TenantID: row.TenantID, Name: row.Name, AvatarURL: row.AvatarUrl, Role: row.Role, Email: row.Email, HasPassword: row.HasPassword}, nil
}

func (s *Sessions) Destroy(w http.ResponseWriter, r *http.Request) error {
	if token := cookie(r); token != "" {
		if err := s.q.DeleteSession(r.Context(), crypto.SHA256Hex(token)); err != nil {
			return err
		}
	}
	http.SetCookie(w, &http.Cookie{Name: Cookie, Value: "", Path: "/", Expires: time.Unix(0, 0), MaxAge: -1})
	return nil
}

// EndOthers signs the user out everywhere except the request's own session (pass nil to end them all).
func (s *Sessions) EndOthers(ctx context.Context, userID string, r *http.Request) error {
	keep := ""
	if r != nil {
		if token := cookie(r); token != "" {
			keep = crypto.SHA256Hex(token)
		}
	}
	return s.q.DeleteUserSessions(ctx, query.DeleteUserSessionsParams{UserID: userID, KeepHash: keep})
}

// SafeNext allows only same-site paths after sign-in, never another host ("//x" and "/\\x" are hosts to browsers).
func SafeNext(n string) string {
	if strings.HasPrefix(n, "/") && !strings.HasPrefix(n, "//") && !strings.HasPrefix(n, "/\\") {
		return n
	}
	return "/"
}

func (s *Sessions) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/auth/me", s.Required(func(w http.ResponseWriter, r *http.Request, u *User) error {
		return httpx.OK(w, u)
	}))
	mux.Handle("POST /api/auth/logout", httpx.Handle(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.Destroy(w, r); err != nil {
			return err
		}
		return httpx.OK(w, map[string]bool{"ok": true})
	}))
}

func cookie(r *http.Request) string {
	c, err := r.Cookie(Cookie)
	if err != nil {
		return ""
	}
	v, err := url.QueryUnescape(c.Value)
	if err != nil {
		return c.Value
	}
	return v
}

type Handler func(w http.ResponseWriter, r *http.Request, u *User) error

// Required lets only signed-in users through. Writes must come from our own origin: agent output can contain links
// and the cookie is sent with any request to this host, so this stops cross-site requests riding on it.
func (s *Sessions) Required(h Handler) http.Handler {
	return httpx.Handle(func(w http.ResponseWriter, r *http.Request) error {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.sameOrigin(r) {
			return httpx.Forbidden("cross-origin request")
		}
		u, err := s.User(r)
		if err != nil {
			return err
		}
		if u == nil {
			return httpx.Unauthorized()
		}
		return h(w, r, u)
	})
}

// Public is for writes that need no session yet (signing in): still only from our own origin, so another site
// can't sign a visitor into an account of its choosing.
func (s *Sessions) Public(h httpx.HandlerFunc) http.Handler {
	return httpx.Handle(func(w http.ResponseWriter, r *http.Request) error {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.sameOrigin(r) {
			return httpx.Forbidden("cross-origin request")
		}
		return h(w, r)
	})
}

func (s *Sessions) Admin(h Handler) http.Handler {
	return s.Required(func(w http.ResponseWriter, r *http.Request, u *User) error {
		if u.Role != "admin" {
			return httpx.Forbidden("需要管理员权限")
		}
		return h(w, r, u)
	})
}

func (s *Sessions) sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("origin")
	if origin == "" {
		return true // non-browser clients; browsers always send Origin on cross-site writes
	}
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" {
		return false
	}
	pub, err := url.Parse(s.publicURL)
	if err == nil && o.Scheme == pub.Scheme && o.Host == pub.Host {
		return true
	}
	return o.Host == r.Host
}
