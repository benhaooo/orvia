package feishu

import (
	"context"
	"time"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// 长连接的健康状态由持有连接的 gateway 写入 feishu_connection，供管理后台跨进程读取；
// 超过 90 秒未刷新即视为当前没有活跃连接的 gateway。

const statusStale = 90 * time.Second

type ConnectionStatus struct {
	// 取值：idle | connecting | connected | reconnecting | failed
	State string
	Error string
	At    time.Time
}

// ReadStatus 返回应用 appID 的连接状态；表里记的是换掉的应用时，视为没有连接过。
func ReadStatus(ctx context.Context, q *query.Queries, appID string) (*ConnectionStatus, *time.Time, error) {
	row, err := q.FeishuConnection(ctx, appID)
	if db.NoRows(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if time.Since(row.UpdatedAt) > statusStale {
		return nil, row.LastEventAt, nil
	}
	s := &ConnectionStatus{State: row.State, At: row.UpdatedAt}
	if row.Error != nil {
		s.Error = *row.Error
	}
	return s, row.LastEventAt, nil
}
