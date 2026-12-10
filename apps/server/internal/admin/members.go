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

// keepAdminWayIn 执行可能削弱管理员登录能力的变更，若会导致失去最后一位可用密码登录的活跃管理员则回滚：
// 密码登录是 SSO 或飞书故障时的兜底后台入口。若原本就不存在密码管理员（如 dev-session 创建的账号），则放行变更。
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

// UpdateMember 修改其他成员的角色或状态（不允许修改自己）。停用时同时退出他的全部登录、停用他的定时任务。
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
		if err != nil || status == nil || *status != "disabled" {
			return err
		}
		// 停用即刻生效：退出全部登录；定时任务以他的权限运行，一并停用（重新启用成员时不会自动恢复）。
		if err := q.DeleteAllSessions(ctx, id); err != nil {
			return err
		}
		return q.DisableUserTasks(ctx, id)
	})
}

type AccountInput struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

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

// SetAccount 更新成员的登录邮箱，仅在传入非空 password 时更新密码（为空则保留原密码），并返回密码是否变更以便调用方失效旧会话。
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

// RemovePassword 清除成员的密码登录凭证；清除后仍可通过 SSO 或飞书继续登录。
func (s *Service) RemovePassword(ctx context.Context, tenantID, id string) error {
	return s.keepAdminWayIn(ctx, tenantID, func(q *query.Queries) error {
		n, err := q.SetUserPassword(ctx, query.SetUserPasswordParams{ID: id, TenantID: tenantID, PasswordHash: nil})
		if err == nil && n == 0 {
			return apperr.ErrNotFound
		}
		return err
	})
}
