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

// Profile is how someone gets in and which platforms they have linked, for their own page.
type Profile struct {
	Email       *string  `json:"email"`
	HasPassword bool     `json:"hasPassword"`
	SSO         []string `json:"sso"`
	Feishu      struct {
		// Available: the company uses Feishu, so linking means something.
		Available bool `json:"available"`
		Linked    bool `json:"linked"`
		// SaveToDrive: the admin turned on saving files to Feishu.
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

// UnlinkFeishu forgets someone's Feishu account and its tokens. Not when it is their only way in. If they message
// the bot afterwards, it makes them a new member again, to be merged by linking.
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
