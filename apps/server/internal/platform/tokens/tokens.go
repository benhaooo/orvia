// Package tokens 取用员工本人授权的令牌。飞书和连接器各有自己的表，什么时候刷新、什么时候删除只在这里判断。
package tokens

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

var (
	// ErrUnauthorized 表示员工还没有授权，或授权已经失效，要请他本人授权。
	ErrUnauthorized = errors.New("not authorized by the member")
	// ErrRefused 表示授权服务器明确说刷新令牌不能用了。Grant.Refresh 返回它时，这份授权作废；
	// 返回其他错误时保留，例如网络不通、对方临时故障、限流，或应用配置不对。
	ErrRefused = errors.New("refused by the authorization server")
)

// 表示刷新令牌不能用的错误码。invalid_grant 是 OAuth 标准（RFC 6749 5.2 节），另外两个是 GitHub 和 Slack 自己的。
var refusals = map[string]bool{"invalid_grant": true, "bad_refresh_token": true, "invalid_refresh_token": true}

// Refused 从授权服务器的 HTTP 状态和 OAuth 错误码（响应里的 error）判断，是不是明确拒绝了刷新令牌。
func Refused(status int, code string) bool { return !Temporary(status) && refusals[code] }

// Temporary 表示对方临时故障或限流，这时响应的内容不能说明令牌有没有效。
func Temporary(status int) bool {
	return status >= http.StatusInternalServerError || status == http.StatusTooManyRequests
}

// 离过期不到这么久就刷新，防止令牌在调用途中过期。
const refreshMargin = 2 * time.Minute

// Issued 是授权服务器签发的令牌，字段名和 OAuth 的响应一致，时长以秒为单位。
type Issued struct {
	AccessToken string `json:"access_token"`
	// 0 表示没有告诉什么时候过期。
	ExpiresIn             int64  `json:"expires_in"`
	RefreshToken          string `json:"refresh_token"`
	RefreshTokenExpiresIn int64  `json:"refresh_token_expires_in"`
	Scope                 string `json:"scope"`
}

// Row 是存进库里的令牌，两个令牌都用 crypto.Box 加密。
type Row struct {
	Access string
	// nil 表示不能刷新，到期后要重新授权。
	Refresh *string
	// nil 表示不知道什么时候过期，一直用到被拒绝。
	ExpiresAt        *time.Time
	RefreshExpiresAt *time.Time
	Scope            string
}

func Seal(box *crypto.Box, t *Issued) Row {
	r := Row{Access: box.Encrypt(t.AccessToken), ExpiresAt: after(t.ExpiresIn), RefreshExpiresAt: after(t.RefreshTokenExpiresIn), Scope: t.Scope}
	if t.RefreshToken != "" {
		sealed := box.Encrypt(t.RefreshToken)
		r.Refresh = &sealed
	}
	return r
}

func after(seconds int64) *time.Time {
	if seconds <= 0 {
		return nil
	}
	t := time.Now().Add(time.Duration(seconds) * time.Second)
	return &t
}

// Grant 是一名成员对一个系统的授权。
type Grant interface {
	// Lock 读出令牌并锁住那一行，因为刷新令牌多半只能用一次，不能两处同时刷新。还没有授权时返回 pgx.ErrNoRows。
	Lock(ctx context.Context, q *query.Queries) (Row, error)
	Refresh(ctx context.Context, refreshToken string) (*Issued, error)
	Save(ctx context.Context, q *query.Queries, r Row) error
	Delete(ctx context.Context, q *query.Queries) error
}

// Access 返回能用的访问令牌，快过期时先刷新。没有授权或授权已经失效时返回 ErrUnauthorized。
func Access(ctx context.Context, pool *db.Pool, box *crypto.Box, g Grant) (string, error) {
	var token string
	err := db.Tx(ctx, pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		row, err := g.Lock(ctx, q)
		if db.NoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if row.ExpiresAt == nil || time.Until(*row.ExpiresAt) > refreshMargin {
			token, err = box.Decrypt(row.Access)
			return err
		}
		if row.Refresh == nil || (row.RefreshExpiresAt != nil && row.RefreshExpiresAt.Before(time.Now())) {
			return g.Delete(ctx, q)
		}
		old, err := box.Decrypt(*row.Refresh)
		if err != nil {
			return err
		}
		fresh, err := g.Refresh(ctx, old)
		if errors.Is(err, ErrRefused) {
			slog.Warn("refresh token refused", "err", err)
			return g.Delete(ctx, q)
		}
		if err != nil {
			return err
		}
		next := Seal(box, fresh)
		// 响应里没有的，表示沿用原来的。
		if next.Refresh == nil {
			next.Refresh = row.Refresh
		}
		if next.RefreshExpiresAt == nil {
			next.RefreshExpiresAt = row.RefreshExpiresAt
		}
		next.Scope = cmp.Or(next.Scope, row.Scope)
		token = fresh.AccessToken
		return g.Save(ctx, q, next)
	})
	if err != nil {
		return "", err
	}
	if token == "" {
		return "", ErrUnauthorized
	}
	return token, nil
}
