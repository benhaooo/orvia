// Package dbtest 给依赖数据库的测试准备空库。
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
)

// Pool 返回一个刚迁移好、只给这个测试用的库，测试结束时删掉。
//
// ORVIA_TEST_DATABASE_URL 指向一个 Postgres，连的是哪个库都行，但角色要能建库和删库。
// 未设置时跳过测试；make test-db 会要求设置，不让这些测试悄悄跳过。
//
// 第一次用到某组迁移时，先建模板库 orvia_test_tpl_<db.SchemaDigest()> 并迁移好，
// 之后每个测试从模板复制，只需几十毫秒。迁移变了会建新模板，并删掉旧的。
func Pool(t testing.TB) *db.Pool {
	t.Helper()
	base := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to a Postgres where this role can create databases")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })

	name := "orvia_test_" + randomHex()
	dsn, err := withDatabase(base, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := clone(ctx, admin, base, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := admin.Exec(ctx, "drop database if exists "+ident(name)+" with (force)")
		if err != nil {
			// 库里正有自动清理进程时，非超级用户不能强制断开它；不带 force 时 Postgres 会自己让清理进程退出。
			_, err = admin.Exec(ctx, "drop database if exists "+ident(name))
		}
		if err != nil {
			t.Errorf("drop test database %s: %v", name, err)
		}
	})

	pool, err := db.Open(ctx, dsn, 30)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// clone 从模板复制出 name。模板不存在时先建好。
// 多个包的测试会同时跑，所以建模板和复制都在同一把咨询锁里：复制要求没有别的连接连着模板。
func clone(ctx context.Context, admin *pgx.Conn, base, name string) error {
	if _, err := admin.Exec(ctx, "select pg_advisory_lock(hashtext('orvia_test_tpl'))"); err != nil {
		return err
	}
	defer func() { _, _ = admin.Exec(ctx, "select pg_advisory_unlock(hashtext('orvia_test_tpl'))") }()

	tpl := "orvia_test_tpl_" + db.SchemaDigest()
	var exists bool
	if err := admin.QueryRow(ctx, "select exists (select from pg_database where datname = $1)", tpl).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if err := buildTemplate(ctx, admin, base, tpl); err != nil {
			return err
		}
	}
	_, err := admin.Exec(ctx, "create database "+ident(name)+" template "+ident(tpl))
	return err
}

func buildTemplate(ctx context.Context, admin *pgx.Conn, base, tpl string) error {
	rows, err := admin.Query(ctx, "select datname from pg_database where datname like 'orvia\\_test\\_tpl\\_%' and datname <> $1", tpl)
	if err != nil {
		return err
	}
	stale, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, old := range stale {
		if _, err := admin.Exec(ctx, "drop database if exists "+ident(old)+" with (force)"); err != nil {
			return err
		}
	}

	if _, err := admin.Exec(ctx, "create database "+ident(tpl)); err != nil {
		return err
	}
	dsn, err := withDatabase(base, tpl)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, dsn, 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		// 迁移失败的模板不能留下，否则下次会直接拿来复制。
		pool.Close()
		_, _ = admin.Exec(ctx, "drop database if exists "+ident(tpl)+" with (force)")
		return err
	}
	return nil
}

// withDatabase 把连接串换成连 name 这个库。只接受 postgres:// 形式：解析不了时不能退回原库。
func withDatabase(base, name string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errors.New("ORVIA_TEST_DATABASE_URL must be a postgres:// URL")
	}
	u.Path = "/" + name
	return u.String(), nil
}

func ident(s string) string { return pgx.Identifier{s}.Sanitize() }

func randomHex() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
