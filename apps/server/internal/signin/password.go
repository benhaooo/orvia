package signin

import (
	"context"
	"crypto/subtle"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/apperr"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

const (
	minPassword = 8
	maxPassword = 128
)

// NormalizeEmail returns the lower-cased bare address, or an error for anything that isn't one.
func NormalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || a.Name != "" {
		return "", apperr.Invalidf("邮箱格式不对")
	}
	return email, nil
}

func ValidPassword(p string) error {
	if n := utf8.RuneCountInString(p); n < minPassword || n > maxPassword {
		return apperr.Invalidf("密码至少 %d 位", minPassword)
	}
	if strings.TrimSpace(p) == "" {
		return apperr.Invalidf("密码不能全是空格")
	}
	return nil
}

type SetupInput struct {
	Code     string `json:"code"`
	Company  string `json:"company"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type Account struct {
	UserID   string
	TenantID string
}

// Setup creates the first admin and names the company. It works only while there is no admin.
func (s *Service) Setup(ctx context.Context, in SetupInput, ip string) (*Account, error) {
	limits := []limit{{"setup", 100}, {"setup:ip:" + ip, 10}}
	if err := s.throttled(ctx, limits...); err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(normalizeCode(in.Code)), []byte(normalizeCode(s.SetupCode()))) != 1 {
		s.failed(ctx, limits...)
		return nil, apperr.Invalidf("安装口令不对")
	}
	company, name := strings.TrimSpace(in.Company), strings.TrimSpace(in.Name)
	if company == "" || utf8.RuneCountInString(company) > 50 {
		return nil, apperr.Invalidf("请填写企业名称（50 字以内）")
	}
	if name == "" || utf8.RuneCountInString(name) > 50 {
		return nil, apperr.Invalidf("请填写你的名字（50 字以内）")
	}
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	if err := ValidPassword(in.Password); err != nil {
		return nil, err
	}
	hash := crypto.HashPassword(in.Password)

	var acc Account
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		t, err := q.SignInTenant(ctx)
		if err != nil {
			return err
		}
		if err := q.AdminLock(ctx, t.ID); err != nil {
			return err
		}
		if has, err := q.HasAdmin(ctx, t.ID); err != nil || has {
			if err == nil {
				err = apperr.Invalidf("已经创建过管理员了，请直接登录。")
			}
			return err
		}
		if err := q.SetTenantName(ctx, query.SetTenantNameParams{ID: t.ID, Name: company}); err != nil {
			return err
		}
		id, err := q.CreateAccount(ctx, query.CreateAccountParams{TenantID: t.ID, Name: name, Role: "admin", Email: &email, PasswordHash: &hash})
		if db.UniqueViolation(err) {
			return apperr.Invalidf("这个邮箱已经被别的成员使用了")
		}
		acc = Account{UserID: id, TenantID: t.ID}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &acc, nil
}

// Login checks an email and password. Members may only use it when the admin allows; admins always may, so there
// is a way in when SSO is broken.
func (s *Service) Login(ctx context.Context, email, password, ip string) (*Account, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	limits := []limit{{"email:" + email, 10}, {"ip:" + ip, 100}}
	if err := s.throttled(ctx, limits...); err != nil {
		return nil, err
	}
	t, err := s.q.SignInTenant(ctx)
	if err != nil {
		return nil, err
	}
	var hash *string
	u, err := s.q.UserByEmail(ctx, query.UserByEmailParams{TenantID: t.ID, Email: email})
	switch {
	case err == nil:
		hash = u.PasswordHash
	case !db.NoRows(err):
		return nil, err
	}
	if !crypto.CheckPasswordOrDummy(hash, password) {
		s.failed(ctx, limits...)
		return nil, apperr.Invalidf("邮箱或密码不对")
	}
	_ = s.q.ClearSignInFailures(ctx, "email:"+email)
	if u.Status != "active" {
		return nil, apperr.Invalidf("你的账号已被停用，请联系管理员。")
	}
	if u.Role != "admin" && !t.MemberPasswordLogin {
		return nil, apperr.Invalidf("管理员没有开放成员用账号密码登录，请使用页面上的其他登录方式。")
	}
	return &Account{UserID: u.ID, TenantID: u.TenantID}, nil
}

// ChangePassword is someone changing their own password; they must know the current one.
func (s *Service) ChangePassword(ctx context.Context, tenantID, userID, current, next string) error {
	limits := []limit{{"user:" + userID, 10}}
	if err := s.throttled(ctx, limits...); err != nil {
		return err
	}
	hash, err := s.q.UserPassword(ctx, userID)
	if err != nil {
		return err
	}
	if hash == nil {
		return apperr.Invalidf("你的账号还没有密码，请让管理员设置。")
	}
	if !crypto.CheckPassword(*hash, current) {
		s.failed(ctx, limits...)
		return apperr.Invalidf("当前密码不对")
	}
	if err := ValidPassword(next); err != nil {
		return err
	}
	h := crypto.HashPassword(next)
	_, err = s.q.SetUserPassword(ctx, query.SetUserPasswordParams{ID: userID, TenantID: tenantID, PasswordHash: &h})
	return err
}
