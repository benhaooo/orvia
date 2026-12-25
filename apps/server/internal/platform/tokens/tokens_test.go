package tokens

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

// fakeGrant 把令牌存在内存里。row 为 nil 表示还没有授权。
type fakeGrant struct {
	row     *Row
	refresh func() (*Issued, error)
}

func (g *fakeGrant) Lock(context.Context, *query.Queries) (Row, error) {
	if g.row == nil {
		return Row{}, pgx.ErrNoRows
	}
	return *g.row, nil
}

func (g *fakeGrant) Refresh(_ context.Context, refreshToken string) (*Issued, error) {
	if refreshToken != "旧的刷新令牌" {
		return nil, errors.New("wrong refresh token " + refreshToken)
	}
	return g.refresh()
}

func (g *fakeGrant) Save(_ context.Context, _ *query.Queries, r Row) error { g.row = &r; return nil }
func (g *fakeGrant) Delete(context.Context, *query.Queries) error          { g.row = nil; return nil }

func TestAccess(t *testing.T) {
	pool := dbtest.Pool(t)
	box := crypto.New("test")
	stored := func(expiresIn, refreshExpiresIn int64, refreshToken string) *Row {
		r := Seal(box, &Issued{AccessToken: "旧的", ExpiresIn: expiresIn, RefreshToken: refreshToken, RefreshTokenExpiresIn: refreshExpiresIn})
		return &r
	}
	past := stored(1, 0, "旧的刷新令牌")
	gone := time.Now().Add(-time.Minute)
	past.RefreshExpiresAt = &gone
	offline := errors.New("connection refused")
	for _, c := range []struct {
		name    string
		row     *Row
		refresh func() (*Issued, error)
		want    string
		err     error
		// 之后库里还有没有这份授权。
		kept bool
	}{
		{name: "never authorized", err: ErrUnauthorized},
		{name: "still valid", row: stored(3600, 0, ""), want: "旧的", kept: true},
		{name: "no known expiry", row: stored(0, 0, ""), want: "旧的", kept: true},
		{name: "expiring without a refresh token", row: stored(60, 0, ""), err: ErrUnauthorized},
		{name: "refresh token expired", row: past, err: ErrUnauthorized},
		{name: "refreshed", row: stored(60, 0, "旧的刷新令牌"), refresh: func() (*Issued, error) { return &Issued{AccessToken: "新的", ExpiresIn: 3600}, nil }, want: "新的", kept: true},
		{name: "refresh refused", row: stored(60, 0, "旧的刷新令牌"), refresh: func() (*Issued, error) { return nil, ErrRefused }, err: ErrUnauthorized},
		// 回归：以前网络不通也删掉授权，员工要重新授权一次。
		{name: "server unreachable", row: stored(60, 0, "旧的刷新令牌"), refresh: func() (*Issued, error) { return nil, offline }, err: offline, kept: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := &fakeGrant{row: c.row, refresh: c.refresh}
			got, err := Access(t.Context(), pool, box, g)
			if got != c.want || !errors.Is(err, c.err) || (g.row != nil) != c.kept {
				t.Fatalf("got %q, %v; kept %v", got, err, g.row != nil)
			}
			if c.want == "新的" {
				// 没有给新的刷新令牌时，接着用旧的。
				if old, err := box.Decrypt(*g.row.Refresh); err != nil || old != "旧的刷新令牌" {
					t.Fatalf("refresh token %q, %v", old, err)
				}
			}
		})
	}
}
