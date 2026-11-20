package feishu

import (
	"context"
	"time"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// The long connection's health, as seen by whichever gateway holds it. Kept in integration_status so the admin
// console can read it from any process; an entry not refreshed for 90 s means no gateway is connected.

const statusStale = 90 * time.Second

// ConnectionStatus is the state of an app's long connection.
type ConnectionStatus struct {
	// idle | connecting | connected | reconnecting | failed
	State string
	Error string
	At    time.Time
}

// ReadStatus is the connection status (nil when nobody holds the connection) and when the last event arrived.
func ReadStatus(ctx context.Context, q *query.Queries, appID string) (*ConnectionStatus, *time.Time, error) {
	row, err := q.ConnectionStatus(ctx, appID)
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
