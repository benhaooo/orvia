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

// User is the signed-in user.
type User struct {
	ID        string  `json:"id"`
	TenantID  string  `json:"-"`
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatarUrl"`
	Role      string  `json:"role"`
}

type Sessions struct {
	q         *query.Queries
	publicURL string
}

func New(pool *db.Pool, publicURL string) *Sessions { return &Sessions{q: query.New(pool), publicURL: publicURL} }

// Create starts a session for a user and sets the cookie.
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

// User is the signed-in, active user of a request, or nil.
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
	return &User{ID: row.ID, TenantID: row.TenantID, Name: row.Name, AvatarURL: row.AvatarUrl, Role: row.Role}, nil
}

// Destroy ends the request's session and clears the cookie.
func (s *Sessions) Destroy(w http.ResponseWriter, r *http.Request) error {
	if token := cookie(r); token != "" {
		if err := s.q.DeleteSession(r.Context(), crypto.SHA256Hex(token)); err != nil {
			return err
		}
	}
	http.SetCookie(w, &http.Cookie{Name: Cookie, Value: "", Path: "/", Expires: time.Unix(0, 0), MaxAge: -1})
	return nil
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

// Handler is an API handler that needs a signed-in user.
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

// Admin lets only signed-in admins through.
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
