// Package auth 负责 Web 会话认证：将随机 token 存入 httpOnly Cookie（数据库仅存其哈希），
// 并为各类 API handler 提供统一的鉴权与同源校验包装器。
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
	http.SetCookie(w, &http.Cookie{
		Name: Cookie, Value: "", Path: "/", Expires: time.Unix(0, 0), MaxAge: -1, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.publicURL, "https://"),
	})
	return nil
}

// EndOthers 清除指定用户在其他端的所有会话，仅保留当前请求携带的会话（传入 nil 时清除全部会话）。
func (s *Sessions) EndOthers(ctx context.Context, userID string, r *http.Request) error {
	keep := ""
	if r != nil {
		if token := cookie(r); token != "" {
			keep = crypto.SHA256Hex(token)
		}
	}
	return s.q.DeleteUserSessions(ctx, query.DeleteUserSessionsParams{UserID: userID, KeepHash: keep})
}

// SafeNext 校验登录后的跳转路径，仅允许同站相对路径（浏览器会将 "//x" 与 "/\\x" 解析为外部主机，需拦截）。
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
	// 登出不要求已登录，但同样要同源检查：否则别的网站能让访问者退出登录。
	mux.Handle("POST /api/auth/logout", s.Public(func(w http.ResponseWriter, r *http.Request) error {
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

// Required 仅放行已登录用户，且要求所有写请求必须同源：智能体输出可能包含外部链接，
// 而浏览器会自动在跨站请求中附带 Cookie，以此防止跨站请求伪造（CSRF）。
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

// Public 用于尚未建立会话的公开接口（如登录、初始化），但仍强制校验写请求同源，
// 防止第三方站点诱导访问者登录到攻击者指定的账号（Login CSRF）。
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
		return true // 非浏览器客户端无 Origin 头；浏览器发起跨站写请求时必定携带 Origin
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
