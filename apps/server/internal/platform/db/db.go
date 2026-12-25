package db

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"runtime/debug"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

type Pool = pgxpool.Pool

// Open 强制连接使用 UTC 时区，确保 Postgres 与 Go 各自序列化的 JSON 时间戳一致。
func Open(ctx context.Context, url string, maxConns int32) (*Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	return pgxpool.NewWithConfig(ctx, cfg)
}

//go:embed migrations/*.sql
var migrations embed.FS

// ErrNewerSchema 表示表结构来自更新的版本。旧程序继续运行会写坏数据，所以拒绝启动。
var ErrNewerSchema = errors.New("the database belongs to a newer Orvia version; run that version, or restore the backup taken before the upgrade")

// Migrated 报告表结构是否已是程序需要的版本；比程序新时返回 ErrNewerSchema。
// 直接查版本表：goose 遇到更新的版本会忽略，River 返回的错误又和连接失败分不开。
func Migrated(ctx context.Context, pool *Pool) (bool, error) {
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return false, err
	}
	app, err := goose.NumericComponent(files[len(files)-1].Name())
	if err != nil {
		return false, err
	}
	river, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return false, err
	}
	jobs := river.AllVersions()
	done := true
	for _, t := range []struct {
		name, column string
		latest       int64
	}{
		{"goose_db_version", "version_id", app},
		{"river_migration", "version", int64(jobs[len(jobs)-1].Version)},
	} {
		var exists bool
		if err := pool.QueryRow(ctx, "select to_regclass($1) is not null", t.name).Scan(&exists); err != nil {
			return false, err
		}
		var current int64
		if exists {
			if err := pool.QueryRow(ctx, "select coalesce(max("+t.column+"), 0) from "+t.name).Scan(&current); err != nil {
				return false, err
			}
		}
		if current > t.latest {
			return false, ErrNewerSchema
		}
		done = done && current == t.latest
	}
	return done, nil
}

// Migrate 执行业务库与 River 队列的数据库迁移。
func Migrate(ctx context.Context, pool *Pool) error {
	if done, err := Migrated(ctx, pool); err != nil || done {
		return err
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub, goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	results, err := p.Up(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	for _, r := range results {
		slog.Info("migration applied", "version", r.Source.Version, "ms", r.Duration.Milliseconds())
	}

	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	if _, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("migrate job queue: %w", err)
	}
	return nil
}

// SchemaDigest 标识 Migrate 建出的表结构：迁移文件或 River 的版本变了，它就变。
// 测试用它判断迁移好的模板库还能不能用。
func SchemaDigest() string {
	h := sha256.New()
	_ = fs.WalkDir(migrations, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := migrations.ReadFile(path)
		h.Write([]byte(path))
		h.Write(data)
		return err
	})
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/riverqueue/river/riverdriver/riverpgxv5" {
				h.Write([]byte(dep.Version))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func NoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func UniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func NilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func Tx(ctx context.Context, pool *Pool, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, pool, fn)
}
