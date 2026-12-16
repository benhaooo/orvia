package sandbox

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// 测试会把 roomPoll 调短。
var roomPoll = 5 * time.Second

// seat 代表并发运行上限中的一个名额占位。会话沙箱通过 sandboxes 表行占位：新建时先写入无 sandbox_id 的占位行（create != nil），
// 恢复暂停沙箱时刷新 last_used_at；不属于任何会话的一次性沙箱（ephemeral）则写入 sandbox_ephemeral 表，有效期为 ephemeral。
type seat struct {
	conversationID string
	create         *machine
	lastUsed       time.Time
	ephemeral      time.Duration

	ephemeralID string
}

// withRoom 先抢占名额（名额满或服务端资源不足时最多等待重试 wait，wait 为 0 时只试一次），随后在锁外执行 start。
// 每次抢占前重读配置，等待期间管理员调高上限对正在等的任务立即生效。
// 若 start 失败会归还名额；一次性沙箱的名额在结束后通过 release 主动释放。
func (s *Service) withRoom(ctx context.Context, seat *seat, wait time.Duration, start func() (*Sandbox, error)) (*Sandbox, error) {
	deadline := time.Now().Add(wait)
	for {
		st, err := s.Settings(ctx)
		if err != nil {
			return nil, err
		}
		claimed, err := s.claim(ctx, st, seat)
		if err != nil {
			return nil, err
		}
		if claimed {
			sbx, err := start()
			if err == nil {
				return sbx, nil
			}
			s.giveBack(ctx, seat, err)
			if !errors.Is(err, ErrNoCapacity) {
				return nil, err
			}
		}
		if !time.Now().Before(deadline) {
			return nil, ErrNoCapacity
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(roomPoll):
		}
	}
}

// claim 在持有全局 advisory lock 的单个事务内统计占用并抢占名额，确保跨进程并发启动的对话和一次性沙箱不会超卖名额。
// 锁仅覆盖这两条数据库语句，实际创建沙箱在释放锁后进行。
func (s *Service) claim(ctx context.Context, st Settings, seat *seat) (bool, error) {
	claimed := false
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockSandboxRoom(ctx); err != nil {
			return err
		}
		conv := seat.conversationID
		if conv == "" {
			conv = "00000000-0000-0000-0000-000000000000"
		}
		n, err := q.ActiveSandboxes(ctx, query.ActiveSandboxesParams{ConversationID: conv, IdleMinutes: int32(st.IdleMinutes)})
		if err != nil || int(n) >= st.MaxRunning {
			return err
		}
		switch {
		case seat.conversationID == "":
			seat.ephemeralID, err = q.ClaimEphemeral(ctx, int32(seat.ephemeral.Seconds()))
		case seat.create != nil:
			err = q.ClaimNewSandbox(ctx, query.ClaimNewSandboxParams{
				ConversationID: seat.conversationID,
				Template:       seat.create.Template, Network: seat.create.key(),
			})
		default:
			err = q.TouchSandbox(ctx, seat.conversationID)
		}
		claimed = err == nil
		return err
	})
	return claimed && err == nil, err
}

func (s *Service) giveBack(ctx context.Context, seat *seat, why error) {
	ctx = context.WithoutCancel(ctx)
	var err error
	switch {
	case seat.conversationID == "":
		err = s.release(ctx, seat)
	case seat.create != nil || errors.Is(why, ErrGone):
		err = s.q.KillSandboxRow(ctx, seat.conversationID)
	default:
		err = s.q.RestoreSandboxUse(ctx, query.RestoreSandboxUseParams{ConversationID: seat.conversationID, LastUsedAt: seat.lastUsed})
	}
	if err != nil {
		slog.Warn("give back sandbox place", "conversation", seat.conversationID, "err", err)
	}
}

func (s *Service) release(ctx context.Context, seat *seat) error {
	if seat.ephemeralID == "" {
		return nil
	}
	return s.q.ReleaseEphemeral(context.WithoutCancel(ctx), seat.ephemeralID)
}
