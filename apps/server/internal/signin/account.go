package signin

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"orvia/internal/auth"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// Profile 描述当前用户的登录方式与外部平台绑定状态，供个人账号页展示。
type Profile struct {
	Email       *string  `json:"email"`
	HasPassword bool     `json:"hasPassword"`
	SSO         []string `json:"sso"`
	Feishu      struct {
		// 企业已启用飞书集成时为 true，此时绑定飞书才有意义。
		Available bool `json:"available"`
		Linked    bool `json:"linked"`
		// 管理员已开启将文件保存至飞书云盘的能力。
		SaveToDrive bool `json:"saveToDrive"`
	} `json:"feishu"`
}

func (s *Service) Profile(ctx context.Context, u *auth.User) (*Profile, error) {
	a := &Profile{Email: u.Email, HasPassword: u.HasPassword}
	var err error
	if a.SSO, err = s.q.UserSSOProviders(ctx, u.ID); err != nil {
		return nil, err
	}
	if a.Feishu.Linked, err = s.q.UserFeishuLinked(ctx, u.ID); err != nil {
		return nil, err
	}
	a.Feishu.Available = s.Feishu()
	if a.Feishu.Available {
		on, err := s.q.EnabledPackTools(ctx, query.EnabledPackToolsParams{TenantID: u.TenantID, Kind: "feishu"})
		if err != nil {
			return nil, err
		}
		a.Feishu.SaveToDrive = slices.Contains(on, "save_to_feishu")
	}
	return a, nil
}

// UnlinkFeishu 解除成员的飞书身份绑定并清除其 OAuth token。若飞书是唯一登录方式则禁止解绑。
// 解绑后该用户若再次在飞书向机器人发消息，会重新生成独立成员，后续可通过网页端重新绑定并合并。
func (s *Service) UnlinkFeishu(ctx context.Context, u *auth.User) error {
	if linked, err := s.q.UserFeishuLinked(ctx, u.ID); err != nil || !linked {
		return err
	}
	sso, err := s.q.UserSSOProviders(ctx, u.ID)
	if err != nil {
		return err
	}
	if !u.HasPassword && len(sso) == 0 {
		return apperr.Invalidf("飞书是你唯一的登录方式，先让管理员给你设置账号密码，再解除关联。")
	}
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		if err := q.DeleteFeishuTokens(ctx, u.ID); err != nil {
			return err
		}
		return q.DeleteFeishuIdentities(ctx, u.ID)
	})
}
