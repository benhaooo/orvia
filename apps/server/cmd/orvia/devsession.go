package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

func devSession(ctx context.Context, cfg *config.Config, args []string) error {
	if os.Getenv("APP_ENV") == "production" {
		return errors.New("refusing to run in production")
	}
	name, role := "测试用户", "admin"
	if len(args) > 0 {
		name = args[0]
	}
	if len(args) > 1 && args[1] == "member" {
		role = "member"
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	q := query.New(pool)
	if _, err := q.Deployment(ctx); err != nil {
		return errors.New("start the server once first (it initializes the database)")
	}
	userID, err := q.UserByName(ctx, name)
	if db.NoRows(err) {
		userID, err = q.CreateUser(ctx, query.CreateUserParams{Name: name, Role: role})
	}
	if err != nil {
		return err
	}
	token := crypto.RandomToken()
	if err := q.CreateSession(ctx, query.CreateSessionParams{
		UserID: userID, TokenHash: crypto.SHA256Hex(token),
		ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
	}); err != nil {
		return err
	}
	fmt.Printf("orvia_sid=%s\n", token)
	return nil
}
