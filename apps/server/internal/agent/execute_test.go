package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// 一批 [a, b, seq, c, d]：a、b 并发，seq 在 a、b 结束后单独执行，c、d 在 seq 结束后并发；开始事件和结果都按原顺序。
func TestExecuteSplitsBatchAtSequentialTools(t *testing.T) {
	var (
		mu      sync.Mutex
		active  int
		done    int
		seqDone bool
		arrived = map[string]int{}
		met     = map[string]chan struct{}{"before": make(chan struct{}), "after": make(chan struct{})}
	)
	par := &Tool{Name: "par", Execute: func(ctx context.Context, args json.RawMessage) (Result, error) {
		var p struct{ Group string }
		if err := json.Unmarshal(args, &p); err != nil {
			return Result{}, err
		}
		mu.Lock()
		if p.Group == "after" && !seqDone {
			mu.Unlock()
			return Result{}, errors.New("started before the sequential call finished")
		}
		active++
		arrived[p.Group]++
		if arrived[p.Group] == 2 {
			close(met[p.Group])
		}
		mu.Unlock()
		// 同组两个调用都开始后才结束，串行执行时会在这里超时。
		select {
		case <-met[p.Group]:
		case <-time.After(5 * time.Second):
			return Result{}, errors.New("not run concurrently")
		}
		mu.Lock()
		active--
		done++
		mu.Unlock()
		return Text(p.Group, nil)
	}}
	seq := &Tool{Name: "seq", Sequential: true, Execute: func(context.Context, json.RawMessage) (Result, error) {
		mu.Lock()
		defer mu.Unlock()
		if active != 0 || done != 2 {
			return Result{}, fmt.Errorf("ran alongside other calls: active=%d done=%d", active, done)
		}
		seqDone = true
		return Text("seq", nil)
	}}
	calls := []Block{
		{Type: "toolCall", ID: "a", Name: "par", Arguments: map[string]any{"group": "before"}},
		{Type: "toolCall", ID: "b", Name: "par", Arguments: map[string]any{"group": "before"}},
		{Type: "toolCall", ID: "s", Name: "seq", Arguments: map[string]any{}},
		{Type: "toolCall", ID: "c", Name: "par", Arguments: map[string]any{"group": "after"}},
		{Type: "toolCall", ID: "d", Name: "par", Arguments: map[string]any{"group": "after"}},
	}
	started := ""
	out := execute(t.Context(), calls, map[string]*Tool{"par": par, "seq": seq}, func(e Event) {
		if e.Type == "tool_start" {
			started += e.ToolCallID
		}
	})
	if started != "abscd" {
		t.Fatalf("started in order %s", started)
	}
	want := []struct{ id, text string }{{"a", "before"}, {"b", "before"}, {"s", "seq"}, {"c", "after"}, {"d", "after"}}
	for i, w := range want {
		if out[i].ToolCallID != w.id || out[i].IsError || out[i].Text() != w.text {
			t.Fatalf("result %d = %+v, want %s %q", i, out[i], w.id, w.text)
		}
	}
}

func TestUnknownToolListsTheAvailableOnes(t *testing.T) {
	tools := map[string]*Tool{"search": {}, "bash": {}}
	out := execute(t.Context(), []Block{{Type: "toolCall", ID: "1", Name: "ui"}}, tools, func(Event) {})
	const want = "Tool ui not found. Available tools: bash, search"
	if got := out[0].Content[0].Text; !out[0].IsError || got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
