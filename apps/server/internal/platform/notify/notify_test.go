package notify

import (
	"slices"
	"testing"
)

func newTestHub() *Hub {
	return &Hub{subs: map[string]map[string]map[int]func(string){}, ready: make(chan struct{})}
}

func TestSubscribeKeyGetsOnlyItsPayloadAndResync(t *testing.T) {
	h := newTestHub()
	var keyed, every []string
	h.SubscribeKey(Conv, "c1", func(p string) { keyed = append(keyed, p) })
	h.Subscribe(Conv, func(p string) { every = append(every, p) })

	h.deliver(Conv, "c1")
	h.deliver(Conv, "c2")
	h.deliver(Abort, "c1")
	h.deliverAll(Resync)

	if want := []string{"c1", Resync}; !slices.Equal(keyed, want) {
		t.Errorf("keyed got %q, want %q", keyed, want)
	}
	if want := []string{"c1", "c2", Resync}; !slices.Equal(every, want) {
		t.Errorf("every got %q, want %q", every, want)
	}
}

func TestUnsubscribeDropsEmptiedKeys(t *testing.T) {
	h := newTestHub()
	calls := 0
	off1 := h.SubscribeKey(Confirmation, "a1", func(string) { calls++ })
	off2 := h.SubscribeKey(Confirmation, "a1", func(string) { calls++ })

	off1()
	h.deliver(Confirmation, "a1")
	if calls != 1 {
		t.Fatalf("calls = %d after one unsubscribe, want 1", calls)
	}
	off2()
	h.deliver(Confirmation, "a1")
	if calls != 1 {
		t.Errorf("calls = %d after both unsubscribed, want 1", calls)
	}
	if n := len(h.subs[Confirmation]); n != 0 {
		t.Errorf("%d keys left for the channel, want 0", n)
	}
}
