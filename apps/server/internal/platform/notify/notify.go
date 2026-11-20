// Package notify carries small messages between processes with Postgres LISTEN/NOTIFY. Each process holds one
// listening connection and fans notifications out to in-process subscribers.
package notify

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// The channels. Payloads stay small (ids, short JSON): NOTIFY caps them at 8 KB.
const (
	// Conv: a UI event was written for a conversation. Payload: the conversation id; listeners read the events table.
	Conv = "orvia_conv"
	// Abort: someone pressed stop. Payload: the run id; whichever worker runs it stops.
	Abort = "orvia_abort"
	// Activity: live activity of a tenant for the admin atlas. Payload: "<tenant id>|<json>".
	Activity = "orvia_activity"
	// Channels: an entry point's configuration changed; every process reloads. Payload: the platform.
	Channels = "orvia_channels"
)

var all = []string{Conv, Abort, Activity, Channels}

// Resync is delivered to every subscriber after the listening connection was re-established: anything sent while it
// was down is lost, so subscribers should re-read whatever they follow.
const Resync = ""

// Notifier publishes notifications. The Hub implements it; tests can use their own.
type Notifier interface {
	Publish(ctx context.Context, q query.DBTX, channel, payload string) error
}

type Hub struct {
	cfg *pgx.ConnConfig

	mu    sync.Mutex
	subs  map[string]map[int]func(string)
	next  int
	ready chan struct{}
	once  sync.Once
}

func New(pool *db.Pool) *Hub {
	return &Hub{cfg: pool.Config().ConnConfig.Copy(), subs: map[string]map[int]func(string){}, ready: make(chan struct{})}
}

// Publish sends a notification. Pass a transaction to deliver it only if the transaction commits.
func (h *Hub) Publish(ctx context.Context, q query.DBTX, channel, payload string) error {
	return query.New(q).Notify(ctx, query.NotifyParams{Channel: channel, Payload: payload})
}

// Subscribe calls fn with every payload on the channel (and Resync after a reconnect) until the returned function is called.
// fn runs on the listener goroutine and must not block.
func (h *Hub) Subscribe(channel string, fn func(payload string)) (unsubscribe func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[channel] == nil {
		h.subs[channel] = map[int]func(string){}
	}
	id := h.next
	h.next++
	h.subs[channel][id] = fn
	return func() {
		h.mu.Lock()
		delete(h.subs[channel], id)
		h.mu.Unlock()
	}
}

// Ready waits until the hub listens, so nothing published after it returns is missed.
func (h *Hub) Ready(ctx context.Context) error {
	select {
	case <-h.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run keeps a listening connection open until ctx ends, reconnecting with backoff.
func (h *Hub) Run(ctx context.Context) {
	backoff := time.Second
	first := true
	for ctx.Err() == nil {
		err := h.listen(ctx, func() {
			backoff = time.Second
			h.once.Do(func() { close(h.ready) })
			if !first {
				h.deliverAll(Resync)
			}
			first = false
		})
		if ctx.Err() != nil {
			return
		}
		slog.Warn("notification listener disconnected, reconnecting", "err", err, "in", backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (h *Hub) listen(ctx context.Context, onListening func()) error {
	conn, err := pgx.ConnectConfig(ctx, h.cfg)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	for _, ch := range all {
		if _, err := conn.Exec(ctx, "listen "+pgx.Identifier{ch}.Sanitize()); err != nil {
			return err
		}
	}
	onListening()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		h.deliver(n.Channel, n.Payload)
	}
}

func (h *Hub) deliver(channel, payload string) {
	h.mu.Lock()
	fns := make([]func(string), 0, len(h.subs[channel]))
	for _, fn := range h.subs[channel] {
		fns = append(fns, fn)
	}
	h.mu.Unlock()
	for _, fn := range fns {
		fn(payload)
	}
}

func (h *Hub) deliverAll(payload string) {
	for _, ch := range all {
		h.deliver(ch, payload)
	}
}

// SplitKey splits a "<key>|<rest>" payload.
func SplitKey(payload string) (key, rest string) {
	key, rest, _ = strings.Cut(payload, "|")
	return key, rest
}
