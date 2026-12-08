package admin

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/signin"
)

func (s *Service) Members(ctx context.Context, tenantID string) (json.RawMessage, error) {
	return s.q.Members(ctx, tenantID)
}

// keepAdminWayIn runs a change that may take away an admin's sign-in, and undoes it if it would take away the
// last active admin with a password: that is the way in when SSO or Feishu is broken. Where there was none to
// begin with (admins made by dev-session), other changes still go through.
func (s *Service) keepAdminWayIn(ctx context.Context, tenantID string, change func(q *query.Queries) error) error {
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if err := q.AdminLock(ctx, tenantID); err != nil {
			return err
		}
		before, err := q.PasswordAdmins(ctx, tenantID)
		if err != nil {
			return err
		}
		if err := change(q); err != nil {
			return err
		}
		after, err := q.PasswordAdmins(ctx, tenantID)
		if err != nil {
			return err
		}
		if before > 0 && after == 0 {
			return apperr.Invalidf("至少要留一位能用账号密码登录的管理员，以免单点登录出问题时没人能进后台。")
		}
		return nil
	})
}

// UpdateMember changes someone's role or status (not your own).
func (s *Service) UpdateMember(ctx context.Context, tenantID, meID, id string, role, status *string) error {
	if id == meID {
		return apperr.Invalidf("不能修改自己的角色和状态")
	}
	if role != nil && *role != "admin" && *role != "member" {
		return apperr.Invalidf("Bad Request")
	}
	if status != nil && *status != "active" && *status != "disabled" {
		return apperr.Invalidf("Bad Request")
	}
	return s.keepAdminWayIn(ctx, tenantID, func(q *query.Queries) error {
		n, err := q.UpdateMember(ctx, query.UpdateMemberParams{ID: id, TenantID: tenantID, Role: role, Status: status})
		if err == nil && n == 0 {
			return apperr.ErrNotFound
		}
		return err
	})
}

type AccountInput struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

// CreateAccount adds a member who signs in with an email and password.
func (s *Service) CreateAccount(ctx context.Context, tenantID string, in AccountInput) (string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 50 {
		return "", apperr.Invalidf("请填写名字（50 字以内）")
	}
	if in.Role != "admin" && in.Role != "member" {
		return "", apperr.Invalidf("Bad Request")
	}
	email, err := signin.NormalizeEmail(in.Email)
	if err != nil {
		return "", err
	}
	if err := signin.ValidPassword(in.Password); err != nil {
		return "", err
	}
	hash := crypto.HashPassword(in.Password)
	id, err := s.q.CreateAccount(ctx, query.CreateAccountParams{TenantID: tenantID, Name: name, Role: in.Role, Email: &email, PasswordHash: &hash})
	if db.UniqueViolation(err) {
		return "", apperr.Invalidf("这个邮箱已经被别的成员使用了")
	}
	return id, err
}

// SetAccount sets someone's sign-in email, and their password when one is given (empty keeps it). Their other
// sessions end when the password changes.
func (s *Service) SetAccount(ctx context.Context, tenantID, id, emailIn, password string) (passwordChanged bool, err error) {
	email, err := signin.NormalizeEmail(emailIn)
	if err != nil {
		return false, err
	}
	var hash *string
	if password != "" {
		if err := signin.ValidPassword(password); err != nil {
			return false, err
		}
		h := crypto.HashPassword(password)
		hash = &h
	}
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		n, err := q.SetUserEmail(ctx, query.SetUserEmailParams{ID: id, TenantID: tenantID, Email: &email})
		if db.UniqueViolation(err) {
			return apperr.Invalidf("这个邮箱已经被别的成员使用了")
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.ErrNotFound
		}
		if hash == nil {
			return nil
		}
		_, err = q.SetUserPassword(ctx, query.SetUserPasswordParams{ID: id, TenantID: tenantID, PasswordHash: hash})
		return err
	})
	return hash != nil, err
}

// RemovePassword turns off someone's password sign-in; they keep signing in through SSO or Feishu.
func (s *Service) RemovePassword(ctx context.Context, tenantID, id string) error {
	return s.keepAdminWayIn(ctx, tenantID, func(q *query.Queries) error {
		n, err := q.SetUserPassword(ctx, query.SetUserPasswordParams{ID: id, TenantID: tenantID, PasswordHash: nil})
		if err == nil && n == 0 {
			return apperr.ErrNotFound
		}
		return err
	})
}
