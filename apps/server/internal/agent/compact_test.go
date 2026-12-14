package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

type scripted struct {
	mu       sync.Mutex
	requests []Request
	turn     func(n int, req Request) Message
	n        int
}

func (m *scripted) Stream(_ context.Context, req Request, _ func(Delta)) Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests = append(m.requests, req)
	if req.System == compactSystem {
		if req.Tools != nil {
			panic("summary request has tools")
		}
		return Message{
			Role: RoleAssistant, Content: Content{{Type: "text", Text: "摘要：员工要一份报告，已查完资料。"}}, StopReason: StopDone,
			Usage: &Usage{Input: 50, Output: 20, TotalTokens: 70},
		}
	}
	m.n++
	return m.turn(m.n, req)
}

func toolTurn(id string, prompt int) Message {
	return Message{
		Role: RoleAssistant, StopReason: StopToolUse, Usage: &Usage{Input: prompt, Output: 10, TotalTokens: prompt + 10},
		Content: Content{{Type: "toolCall", ID: id, Name: "noop", Arguments: map[string]any{}}},
	}
}

func doneTurn(text string) Message {
	return Message{Role: RoleAssistant, StopReason: StopDone, Content: Content{{Type: "text", Text: text}}, Usage: &Usage{Input: 100, Output: 5, TotalTokens: 105}}
}

var testRoom = Room{Window: 1100, MaxOutput: 100}

var noopTool = &Tool{Name: "noop", Execute: func(context.Context, json.RawMessage) (Result, error) { return Text("ok", nil) }}

func roles(msgs []Message) string {
	var out []string
	for _, m := range msgs {
		out = append(out, m.Role)
	}
	return strings.Join(out, ",")
}

func TestCompactsAtTheMark(t *testing.T) {
	m := &scripted{turn: func(n int, req Request) Message {
		switch n {
		case 1:
			return toolTurn("c1", 100)
		case 2:
			return toolTurn("c2", 900)
		default:
			return doneTurn("报告好了")
		}
	}}
	var stored []Message
	var events []string
	res := Run(context.Background(), RunOptions{
		Model: m, Tools: []*Tool{noopTool}, Prompt: "做个报告。" + strings.Repeat("背景", 200), Room: testRoom, Seq: 10,
		OnMessage: func(msg Message) error { stored = append(stored, msg); return nil },
		OnEvent:   func(e Event) { events = append(events, e.Type) },
	})

	if res.Text != "报告好了" {
		t.Fatalf("text = %q", res.Text)
	}
	if !strings.Contains(strings.Join(events, ","), "compact_start,compact_end") {
		t.Fatalf("events = %v", events)
	}
	// 序号分配：用户消息 11，c1 12，result 13，c2 14，result 15，compaction 16，最终回复 17
	marker := stored[5]
	if marker.Role != RoleCompaction || marker.Seq != 16 || marker.KeepFrom != 12 || !strings.Contains(marker.Text(), "摘要") {
		t.Fatalf("compaction = %+v", marker)
	}
	last := m.requests[len(m.requests)-1]
	if got := roles(last.Messages); got != "user,assistant,toolResult,assistant,toolResult" {
		t.Fatalf("roles after compaction = %s", got)
	}
	if !strings.Contains(last.Messages[0].Text(), "<summary>") {
		t.Fatalf("first message = %q", last.Messages[0].Text())
	}
	summaryReq := m.requests[2]
	if !strings.Contains(summaryReq.Messages[0].Text(), "【员工】做个报告") {
		t.Fatalf("summary request = %q", summaryReq.Messages[0].Text())
	}
	if res.Usage.Input != 100+900+50+100 {
		t.Fatalf("usage counts the summary call: %+v", res.Usage)
	}

	again := LoadHistory(stored)
	if got := roles(again); got != "user,assistant,toolResult,assistant,toolResult,assistant" {
		t.Fatalf("reloaded roles = %s", got)
	}
	if again[0].Text() != last.Messages[0].Text() || again[0].Compacted != 16 {
		t.Fatalf("reloaded summary differs: %+v", again[0])
	}
	// 压缩之前的 usage 不再计入上下文估算，压缩之后的回复才算。
	c := newCompactor(m, testRoom, again)
	if c.seq != 16 || c.promptSize("", nil, again) != 100+5 {
		t.Fatalf("seq %d, prompt size %d", c.seq, c.promptSize("", nil, again))
	}
	if c.promptSize("", nil, again[:5]) != -1 {
		t.Fatal("usage from before the compaction was trusted")
	}
}

func TestLoadHistoryFromCompaction(t *testing.T) {
	text := func(role, s string, seq int) Message {
		return Message{Role: role, Content: Content{{Type: "text", Text: s}}, StopReason: StopDone, Seq: seq}
	}
	stored := []Message{
		text(RoleUser, "一", 1), text(RoleAssistant, "答一", 2), text(RoleUser, "二", 3), text(RoleAssistant, "答二", 4),
		{Role: RoleCompaction, Content: Content{{Type: "text", Text: "前面聊了一和二"}}, KeepFrom: 3, Seq: 5},
		text(RoleUser, "三", 6), text(RoleAssistant, "答三", 7),
	}
	got := LoadHistory(stored)
	if roles(got) != "user,assistant,user,assistant" {
		t.Fatalf("roles = %s", roles(got))
	}
	if got[0].Compacted != 5 || got[0].Content[0].Text != summaryIntro+"前面聊了一和二\n</summary>" || got[0].Content[1].Text != "二" {
		t.Fatalf("first = %+v", got[0])
	}
	if got[3].Text() != "答三" {
		t.Fatalf("last = %q", got[3].Text())
	}
}

func TestCompactingAgainKeepsTheEarlierSummary(t *testing.T) {
	marker := Message{Role: RoleCompaction, Content: Content{{Type: "text", Text: "第一次的摘要"}}, Seq: 5}
	convo := withSummary(marker, []Message{{Role: RoleUser, Content: Content{{Type: "text", Text: "继续"}}, Seq: 3}})
	convo = append(convo, toolTurn("c1", 10), Message{Role: RoleToolResult, ToolCallID: "c1", ToolName: "noop", Content: Content{{Type: "text", Text: "ok"}}})
	convo[1].Seq, convo[2].Seq = 6, 7
	m := &scripted{}
	c := newCompactor(m, testRoom, convo)
	summary, tail, err := c.summary(context.Background(), convo)
	summary.Seq = 8
	next := withSummary(summary, tail)
	if err != nil {
		t.Fatal(err)
	}
	sent := m.requests[0].Messages[0].Text()
	if !strings.Contains(sent, "【之前的摘要】\n第一次的摘要") || strings.Contains(sent, "<summary>") {
		t.Fatalf("summary request = %q", sent)
	}
	if roles(next) != "user,assistant,toolResult" || next[0].Compacted != 8 || len(next[0].Content) != 1 {
		t.Fatalf("next = %+v", next[0])
	}
}

func TestTrimImages(t *testing.T) {
	var convo []Message
	for i := range 21 {
		convo = append(convo, Message{Seq: i + 1, Role: RoleToolResult, Content: Content{{Type: "text", Text: "p.png"}, {Type: "image", Data: "AAAA", MimeType: "image/png"}}})
	}
	out, before := trimImages(convo)
	if before != 16 {
		t.Fatalf("watermark = %d", before)
	}
	kept := 0
	for i, m := range out {
		if m.Content[1].Type == "image" {
			kept++
			if i < 15 {
				t.Fatalf("an old picture was kept at %d", i)
			}
		} else if m.Content[1].Text != imageDropped || m.Content[0].Text != "p.png" {
			t.Fatalf("message %d = %+v", i, m.Content)
		}
	}
	if kept != imageKeep {
		t.Fatalf("kept %d", kept)
	}
	if convo[0].Content[1].Type != "image" {
		t.Fatal("trimming changed the run's own messages")
	}
	a, _ := json.Marshal(out)
	b, _ := json.Marshal(dropImagesBefore(convo, before))
	if !bytes.Equal(a, b) {
		t.Fatal("the watermark alone does not reproduce the trimmed conversation")
	}
	if _, before := trimImages(out); before != 0 {
		t.Fatal("trimmed again below the limit")
	}
}

func TestTrimImagesDropsWholeMessages(t *testing.T) {
	// 被保留的最早一张图与被清理的图在同一条消息里时，整条消息的图都清理，水位线才能还原同样的结果。
	var convo []Message
	for i := range imageLimit - 1 {
		convo = append(convo, Message{Seq: i + 1, Role: RoleToolResult, Content: Content{{Type: "image", Data: "AAAA"}}})
	}
	convo = append(convo, Message{Seq: imageLimit, Role: RoleToolResult, Content: Content{{Type: "image", Data: "AAAA"}, {Type: "image", Data: "AAAA"}}})
	for i := range imageKeep - 1 {
		convo = append(convo, Message{Seq: imageLimit + 1 + i, Role: RoleToolResult, Content: Content{{Type: "image", Data: "AAAA"}}})
	}
	out, before := trimImages(convo)
	if before != imageLimit+1 {
		t.Fatalf("watermark = %d", before)
	}
	images := 0
	for _, m := range out {
		images += len(m.Images())
	}
	if images != imageKeep-1 {
		t.Fatalf("pictures left: %d", images)
	}
}

func TestTrimImagesSingleOversizedDoesNotPanic(t *testing.T) {
	convo := []Message{{
		Seq:     1,
		Role:    RoleToolResult,
		Content: Content{{Type: "image", Data: strings.Repeat("A", imageBytesLimit+1)}},
	}}
	out, before := trimImages(convo)
	if before != 0 || len(out[0].Images()) != 1 {
		t.Fatalf("before=%d images=%d", before, len(out[0].Images()))
	}
}

func TestNoCompactionWhenLittleToSummarize(t *testing.T) {
	// prompt 和工具本身已占满大部分窗口，对话内容很短时不触发压缩。
	convo := []Message{UserMessage("做个表"), toolTurn("c1", 950), {Role: RoleToolResult, ToolCallID: "c1", ToolName: "noop", Content: Content{{Type: "text", Text: "ok"}}}}
	convo[1].Seq = 2
	c := newCompactor(&scripted{}, testRoom, nil)
	if c.due("", nil, convo) {
		t.Fatal("compacting a conversation with almost nothing in it")
	}
	long := append([]Message{UserMessage(strings.Repeat("背景资料", 100)), doneTurn("收到")}, convo...)
	long[1].Seq = 1
	if !c.due("", nil, long) {
		t.Fatal("not compacting a long conversation past the mark")
	}
}

func TestRoom(t *testing.T) {
	cases := []struct {
		room Room
		want int
	}{
		{Room{}, DefaultContextWindow - defaultOutput},
		{Room{Window: 1_048_576}, DefaultCompactLimit},
		{Room{Window: 1_048_576, Limit: 500_000}, 500_000},
		{Room{Window: 32_000, MaxOutput: 4000}, 28_000},
	}
	for _, c := range cases {
		if got := c.room.tokens(); got != c.want {
			t.Errorf("%+v: %d, want %d", c.room, got, c.want)
		}
	}
	if got := (ModelConfig{ContextWindow: 64_000, MaxOutput: 4000, CompactLimit: 50_000}).Room(); got != (Room{Window: 64_000, MaxOutput: 4000, Limit: 50_000}) {
		t.Errorf("model room: %+v", got)
	}
}

func TestTrimmedPicturesStayTrimmedNextRun(t *testing.T) {
	var stored []Message
	seq := 0
	add := func(m Message) { seq++; m.Seq = seq; stored = append(stored, m) }
	add(UserMessage("看看这些图"))
	for i := range 20 {
		id := fmt.Sprintf("v%d", i)
		add(Message{Role: RoleAssistant, StopReason: StopToolUse, Content: Content{{Type: "toolCall", ID: id, Name: "view", Arguments: map[string]any{}}}})
		add(Message{Role: RoleToolResult, ToolCallID: id, ToolName: "view", Content: Content{{Type: "text", Text: "p.png"}, {Type: "image", Data: "AAAA", MimeType: "image/png"}}})
	}
	add(doneTurn("看完了"))

	picture := &Tool{Name: "view", Execute: func(context.Context, json.RawMessage) (Result, error) {
		return Result{Text: "q.png", Images: []Image{{MimeType: "image/png", Data: "BBBB"}}}, nil
	}}
	m := &scripted{turn: func(n int, req Request) Message {
		if n == 1 {
			return Message{Role: RoleAssistant, StopReason: StopToolUse, Content: Content{{Type: "toolCall", ID: "new", Name: "view", Arguments: map[string]any{}}}}
		}
		return doneTurn("好了")
	}}
	watermark := 0
	Run(context.Background(), RunOptions{
		Model: m, Tools: []*Tool{picture}, History: LoadHistory(stored), Seq: seq, Prompt: "再看一张",
		OnMessage:    func(msg Message) error { stored = append(stored, msg.Stored()); return nil },
		OnImagePrune: func(before int) error { watermark = before; return nil },
	})

	sent := m.requests[len(m.requests)-1].Messages
	images := 0
	for _, msg := range sent {
		images += len(msg.Images())
	}
	if images != imageKeep || watermark == 0 {
		t.Fatalf("pictures sent after trimming: %d, watermark %d", images, watermark)
	}
	images = 0
	for _, msg := range stored {
		images += len(msg.Images())
	}
	if images != 21 {
		t.Fatalf("stored messages lost pictures: %d left", images)
	}

	next := &scripted{turn: func(int, Request) Message { return doneTurn("收到") }}
	Run(context.Background(), RunOptions{
		Model: next, History: LoadHistory(stored), ImagePrunedBefore: watermark, Seq: len(stored), Prompt: "继续",
		OnImagePrune: func(int) error { t.Fatal("trimmed again on the next run"); return nil },
	})
	a, _ := json.Marshal(sent)
	b, _ := json.Marshal(next.requests[0].Messages[:len(sent)])
	if !bytes.Equal(a, b) {
		t.Fatal("the next run does not start from what was sent")
	}
}
