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

// JoinDeniedError 表示按企业的加入规则，不能为这个人自动建成员。
type JoinDeniedError struct{ Reason string }

func (e *JoinDeniedError) Error() string { return e.Reason }

// inApp 在事务里执行 fn，写成员的飞书账号和令牌都要经过它。应用 appID 已换掉时返回 ErrAppChanged；fn 执行期间应用换不了。
// fn 可能执行两次：同一个人的另一个请求刚好先建好了成员时，重来一次就能找到他。
func inApp(ctx context.Context, pool *db.Pool, appID string, fn func(q *query.Queries) error) error {
	run := func() error {
		return db.Tx(ctx, pool, func(tx pgx.Tx) error {
			q := query.New(tx)
			_, err := q.UseFeishuApp(ctx, appID)
			if db.NoRows(err) {
				return ErrAppChanged
			}
			if err != nil {
				return err
			}
			return fn(q)
		})
	}
	err := run()
	if db.UniqueViolation(err) {
		return run()
	}
	return err
}

func findMember(ctx context.Context, q *query.Queries, a Account) (query.FeishuMemberRow, error) {
	return q.FeishuMember(ctx, query.FeishuMemberParams{AppID: a.AppID, OpenID: a.OpenID, UnionID: db.NilIfEmpty(a.UnionID)})
}

func saveAccount(ctx context.Context, q *query.Queries, userID string, a Account) error {
	return q.SaveFeishuAccount(ctx, query.SaveFeishuAccountParams{UserID: userID, AppID: a.AppID, OpenID: a.OpenID, UnionID: db.NilIfEmpty(a.UnionID)})
}

// MemberFor 返回给机器人发消息的人对应的成员 ID，规则见 memberFor。
// lookup 向飞书查询这个人的姓名，查不到时返回空；只在需要姓名时调用。
func MemberFor(ctx context.Context, pool *db.Pool, a Account, lookup func() string) (string, error) {
	q := query.New(pool)
	m, err := findMember(ctx, q, a)
	if err != nil && !db.NoRows(err) {
		return "", err
	}
	name := ""
	if db.NoRows(err) {
		// 不能自动建成员时不查通讯录；真正的判断在下方事务里完成。
		if d, derr := q.Deployment(ctx); derr == nil {
			if ok, _ := signin.CanJoin(d, "", false); ok {
				name = lookup()
			}
		}
	} else if m.Name == UnknownName {
		name = lookup()
	}
	var userID string
	err = inApp(ctx, pool, a.AppID, func(q *query.Queries) error {
		var err error
		userID, err = memberFor(ctx, q, a, name)
		return err
	})
	return userID, err
}

// memberFor 返回飞书账号对应的成员 ID。没有对应成员时按企业加入规则决定能否建为普通成员，不能时返回 *JoinDeniedError；
// 成员已停用时返回 ErrDisabled，不改任何数据。换过应用的成员按 union_id 找到，账号行更新成当前应用下的。name 为空表示不知道姓名。
func memberFor(ctx context.Context, q *query.Queries, a Account, name string) (string, error) {
	m, err := findMember(ctx, q, a)
	if db.NoRows(err) {
		d, err := q.Deployment(ctx)
		if err != nil {
			return "", err
		}
		// 飞书不提供验证过的邮箱。
		if ok, reason := signin.CanJoin(d, "", false); !ok {
			return "", &JoinDeniedError{Reason: reason}
		}
		id, err := q.CreateUser(ctx, query.CreateUserParams{Name: cmp.Or(name, UnknownName), Role: "member"})
		if err != nil {
			return "", err
		}
		return id, saveAccount(ctx, q, id, a)
	}
	if err != nil {
		return "", err
	}
	if m.Status != "active" {
		return "", ErrDisabled
	}
	// 建成员时可能还没有通讯录权限，之后能查到姓名时补上。
	if m.Name == UnknownName && name != "" {
		if err := q.SetUserName(ctx, query.SetUserNameParams{ID: m.UserID, Name: name}); err != nil {
			return "", err
		}
	}
	if m.AppID != a.AppID || m.OpenID != a.OpenID {
		return m.UserID, saveAccount(ctx, q, m.UserID, a)
	}
	return m.UserID, nil
}

// link 把飞书账号关联到成员 userID。这个账号先找过机器人、已有自动建的成员时，把那个成员合并进来；
// 已属于别的正式成员，或属于已停用的成员时拒绝。
func link(ctx context.Context, q *query.Queries, userID string, a Account) error {
	mine, err := q.FeishuOpenID(ctx, userID)
	if err != nil && !db.NoRows(err) {
		return err
	}
	if err == nil && mine != a.OpenID {
		return &UserError{"你已经关联了另一个飞书账号，请先在个人页面解除关联。"}
	}
	found, err := findMember(ctx, q, a)
	if err != nil && !db.NoRows(err) {
		return err
	}
	// 换过应用时，按 union_id 找到的可能就是自己。
	if err == nil && found.UserID != userID {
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
		if err := signin.MergeMember(ctx, q, found.UserID, userID); err != nil {
			return err
		}
	}
	return saveAccount(ctx, q, userID, a)
}
