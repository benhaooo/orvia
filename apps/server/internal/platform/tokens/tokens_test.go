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

func (g *fakeGrant) Delete(context.Context, *query.Queries) error { g.row = nil; return nil }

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
		})
	}
}

// 回归：刷新的响应里没有的内容，以前用空值盖掉原来的。
func TestRefreshKeepsWhatIsNotReturned(t *testing.T) {
	pool := dbtest.Pool(t)
	box := crypto.New("test")
	in := func(d time.Duration) *time.Time { at := time.Now().Add(d); return &at }
	for _, c := range []struct {
		name                  string
		issued                Issued
		refresh, scope        string
		expires, refreshUntil *time.Time
	}{
		{name: "only an access token", issued: Issued{AccessToken: "新的"}, refresh: "旧的刷新令牌", scope: "read write", refreshUntil: in(24 * time.Hour)},
		{name: "everything", issued: Issued{AccessToken: "新的", ExpiresIn: 3600, RefreshToken: "新的刷新令牌", RefreshTokenExpiresIn: 7200, Scope: "read"}, refresh: "新的刷新令牌", scope: "read", expires: in(time.Hour), refreshUntil: in(2 * time.Hour)},
		{name: "no refresh expiry", issued: Issued{AccessToken: "新的", ExpiresIn: 3600, RefreshToken: "新的刷新令牌"}, refresh: "新的刷新令牌", scope: "read write", expires: in(time.Hour), refreshUntil: in(24 * time.Hour)},
	} {
		t.Run(c.name, func(t *testing.T) {
			row := Seal(box, &Issued{AccessToken: "旧的", ExpiresIn: 60, RefreshToken: "旧的刷新令牌", RefreshTokenExpiresIn: 24 * 3600, Scope: "read write"})
			g := &fakeGrant{row: &row, refresh: func() (*Issued, error) { return &c.issued, nil }}
			if token, err := Access(t.Context(), pool, box, g); err != nil || token != "新的" {
				t.Fatal(token, err)
			}
			refresh, err := box.Decrypt(*g.row.Refresh)
			if err != nil || refresh != c.refresh || g.row.Scope != c.scope {
				t.Errorf("refresh token %q, scope %q, %v", refresh, g.row.Scope, err)
			}
			near := func(got, want *time.Time) bool {
				return (got == nil) == (want == nil) && (got == nil || got.Sub(*want).Abs() < time.Minute)
			}
			if !near(g.row.ExpiresAt, c.expires) || !near(g.row.RefreshExpiresAt, c.refreshUntil) {
				t.Errorf("expires %v, refresh expires %v", g.row.ExpiresAt, g.row.RefreshExpiresAt)
			}
		})
	}
}
