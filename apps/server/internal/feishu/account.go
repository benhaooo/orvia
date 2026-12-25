package feishu

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/signin"
)

// UnknownName 是还没有拿到姓名的飞书成员的名字。
const UnknownName = "飞书用户"

// Account 是一个飞书账号。open_id 只在 AppID 这个应用里有效；union_id 换应用也不变，靠它找回原来的成员。
type Account struct {
	AppID   string
	OpenID  string
	UnionID string
}

// ErrDisabled 表示飞书账号对应的成员已停用。
var ErrDisabled = errors.New("member is disabled")

// findMember 查找飞书账号对应的成员，没有时返回 pgx.ErrNoRows。成员的账号行还属于换掉的应用时，更新成现在这个账号。
func findMember(ctx context.Context, q *query.Queries, a Account) (query.FeishuMemberRow, error) {
	m, err := q.FeishuMember(ctx, query.FeishuMemberParams{AppID: a.AppID, OpenID: a.OpenID, UnionID: db.NilIfEmpty(a.UnionID)})
	if err == nil && (m.AppID != a.AppID || m.OpenID != a.OpenID) {
		err = saveAccount(ctx, q, m.UserID, a)
	}
	return m, err
}

func saveAccount(ctx context.Context, q *query.Queries, userID string, a Account) error {
	return q.SaveFeishuAccount(ctx, query.SaveFeishuAccountParams{UserID: userID, AppID: a.AppID, OpenID: a.OpenID, UnionID: db.NilIfEmpty(a.UnionID)})
}

// MemberFor 返回飞书账号对应的成员 ID，第一次来的人建为普通成员；成员已停用时返回 ErrDisabled。
// lookup 查询这个人的姓名，查不到时返回空；只在成员还没有姓名时调用。
func MemberFor(ctx context.Context, pool *db.Pool, a Account, lookup func() string) (string, error) {
	id, err := memberFor(ctx, pool, a, lookup)
	if db.UniqueViolation(err) {
		// 同一个人的另一条消息刚好先建好了成员，重查一次就能找到。
		return memberFor(ctx, pool, a, lookup)
	}
	return id, err
}

func memberFor(ctx context.Context, pool *db.Pool, a Account, lookup func() string) (string, error) {
	q := query.New(pool)
	m, err := findMember(ctx, q, a)
	switch {
	case err == nil && m.Status != "active":
		return "", ErrDisabled
	case err == nil:
		// 建成员时可能还没有通讯录权限，之后能查到姓名时补上。
		if m.Name == UnknownName {
			if n := lookup(); n != "" {
				_ = q.SetUserName(ctx, query.SetUserNameParams{ID: m.UserID, Name: n})
			}
		}
		return m.UserID, nil
	case !db.NoRows(err):
		return "", err
	}
	name := cmp.Or(lookup(), UnknownName)
	var userID string
	err = db.Tx(ctx, pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		var err error
		if userID, err = q.CreateUser(ctx, query.CreateUserParams{Name: name, Role: "member"}); err != nil {
			return err
		}
		return saveAccount(ctx, q, userID, a)
	})
	return userID, err
}

// link 把飞书账号关联到成员 userID。这个账号先找过机器人、已有自动建的成员时，把那个成员合并进来；
// 已属于别的正式成员，或属于已停用的成员时拒绝。
func link(ctx context.Context, pool *db.Pool, userID string, a Account) error {
	return db.Tx(ctx, pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		mine, err := q.FeishuOpenID(ctx, userID)
		if err == nil {
			if mine == a.OpenID {
				return nil
			}
			return &UserError{"你已经关联了另一个飞书账号，请先在个人页面解除关联。"}
		}
		if !db.NoRows(err) {
			return err
		}
		found, err := findMember(ctx, q, a)
		if db.NoRows(err) {
			return saveAccount(ctx, q, userID, a)
		}
		if err != nil {
			return err
		}
		if found.UserID == userID {
			return nil // 换过应用：findMember 已按 union_id 找到自己并更新了账号
		}
		if found.Status != "active" {
			return &UserError{"这个飞书账号对应的成员已被停用，请联系管理员。"}
		}
		botMade, err := q.IsBotMadeMember(ctx, found.UserID)
		if err != nil {
			return err
		}
		if !botMade {
			return &UserError{fmt.Sprintf("这个飞书账号已经属于成员「%s」，请联系管理员。", found.Name)}
		}
		slog.Info("merging the bot-made member into the one linking", "from", found.UserID, "to", userID)
		return signin.MergeMember(ctx, q, found.UserID, userID)
	})
}
