package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestMessageWriteStopsRun(t *testing.T) {
	for _, tc := range []struct {
		name                                     string
		failSeq, maxTurns, modelCalls, toolCalls int
	}{
		{"user", 1, 2, 0, 0},
		{"assistant tool call", 2, 2, 1, 0},
		{"tool result", 3, 2, 1, 1},
		{"final assistant", 4, 2, 2, 1},
		{"out of turns assistant", 4, 1, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scripted{turn: func(n int, _ Request) Message {
				if n == 1 {
					return toolTurn("c1", 10)
				}
				return doneTurn("完成")
			}}
			calls := 0
			tool := &Tool{Name: "noop", Execute: func(context.Context, json.RawMessage) (Result, error) {
				calls++
				return Text("ok", nil)
			}}
			res := Run(t.Context(), RunOptions{
				Model: m, Tools: []*Tool{tool}, MaxTurns: tc.maxTurns,
				OnMessage: func(msg Message) error {
					if msg.Seq == tc.failSeq {
						return errors.New("save failed")
					}
					return nil
				},
			})
			if !strings.Contains(res.Error, "save failed") || res.Aborted || len(res.Messages) != tc.failSeq-1 || m.n != tc.modelCalls || calls != tc.toolCalls {
				t.Fatalf("result=%+v model calls=%d tool calls=%d", res, m.n, calls)
			}
		})
	}
}

func TestCompactionWriteStopsRun(t *testing.T) {
	model := &scripted{turn: func(int, Request) Message { return doneTurn("完成") }}
	history := []Message{UserMessage(strings.Repeat("文字", 1500)), doneTurn("上次的回复")}
	history[0].Seq, history[1].Seq = 1, 2
	history[1].Usage.Input = 1000
	res := Run(t.Context(), RunOptions{
		Model: model, History: history, Seq: 2, Room: testRoom, Prompt: "继续",
		OnMessage: func(m Message) error {
			if m.Role == RoleCompaction {
				return errors.New("save summary")
			}
			return nil
		},
	})
	if !strings.Contains(res.Error, "save summary") || len(model.requests) != 1 || model.requests[0].System != compactSystem || model.n != 0 {
		t.Fatalf("result=%+v calls=%d", res, len(model.requests))
	}
}

func TestImagePruneWriteStopsRun(t *testing.T) {
	model := &scripted{turn: func(int, Request) Message { return doneTurn("完成") }}
	var history []Message
	for i := range imageLimit + 1 {
		history = append(history, Message{Seq: i + 1, Role: RoleToolResult, Content: Content{{Type: "image", Data: "AAAA"}}})
	}
	writes := 0
	res := Run(t.Context(), RunOptions{Model: model, History: history, Seq: len(history), OnImagePrune: func(int) error {
		writes++
		return errors.New("watermark failed")
	}})
	if !strings.Contains(res.Error, "watermark failed") || writes != 1 || len(model.requests) != 0 {
		t.Fatalf("result=%+v writes=%d model calls=%d", res, writes, len(model.requests))
	}
}
