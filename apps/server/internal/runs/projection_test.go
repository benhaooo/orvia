package runs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/platform/tooldesc"
)

func TestAcceptedMessagesRememberTheirPlace(t *testing.T) {
	w, m := queued(t)
	conv := m.ConversationID
	early := ask(t, w, conv, m.UserID, "补充")
	// 推送写不进去，不影响消息的位置。
	execSQL(t, w.Pool, `alter table live_events add constraint reject_text check (type <> 'text')`)
	var calls atomic.Int32
	middle := make(chan string, 1)
	model := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			middle <- ask(t, w, conv, m.UserID, "再补充").ID
			_, _ = fmt.Fprint(rw, "data: "+`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"current_time","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		_, _ = fmt.Fprint(rw, "data: "+`{"choices":[{"delta":{"content":"完成"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer model.Close()
	addDefaultModel(t, w, model.URL)
	work(t, w, conv)
	id := lastRun(t, w, conv)
	assertState(t, w, id, StatusSucceeded, 1)
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
	for message, want := range map[string]string{m.ID: "0", early.ID: "0", <-middle: "3"} {
		if got := scalar(t, w.Pool, "select after_seq::text from user_messages where id=$1 and run_id=$2", message, id); got != want {
			t.Fatalf("after_seq=%s want=%s", got, want)
		}
	}
	if got := scalar(t, w.Pool, "select count(*)::text from audit_logs where run_id=$1 and tool='current_time'", id); got != "1" {
		t.Fatal(got)
	}
	if got := scalar(t, w.Pool, "select data->'content'->0->>'text' from messages where run_id=$1 and seq=5", id); got != "完成" {
		t.Fatal(got)
	}
	// 下一次 run 从对话记录的末尾接着排。
	next := ask(t, w, conv, m.UserID, "继续")
	begin(t, w, conv)
	if got := scalar(t, w.Pool, "select after_seq::text from user_messages where id=$1", next.ID); got != "5" {
		t.Fatalf("after_seq=%s", got)
	}
}

// 途中接收的消息在自己的事务里推送。推送还排着队时，要先等它们写完，否则消息会出现在前面的文字和工具之前。
func TestFlushWaitsForEarlierPushes(t *testing.T) {
	w, r := started(t)
	ctx := t.Context()
	web := NewWebSink(w.Pool, r.ConversationID, r.ID)
	describe := func(string) ToolInfo { return ToolInfo{} }
	for i := range 5 {
		web.Event(agent.Event{Type: "text", Seq: i, Delta: "写"}, describe)
		web.Event(agent.Event{Type: "tool_start", ToolCallID: strconv.Itoa(i)}, describe)
	}
	if err := web.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, w.Pool, "select string_agg(type, ' ' order by id) from live_events where run_id=$1", r.ID); got != "put run text put text put text put text put text put" {
		t.Fatal(got)
	}
	if err := web.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := web.Flush(ctx); err == nil {
		t.Fatal("flushed a closed sink")
	}
}

func TestToolSnapshotAndAuditTransaction(t *testing.T) {
	w, r := started(t)
	name := "当时的名称"
	describe := func(string) ToolInfo { return ToolInfo{Label: name, Desc: tooldesc.Desc{Kind: "read", Summary: "q"}} }
	m := agent.Message{Seq: 1, Role: agent.RoleAssistant, Content: agent.Content{{Type: "toolCall", Name: "c__tool", ID: "call", Arguments: map[string]any{"q": "问题"}}}}
	if err := w.recordMessage(t.Context(), r, m, describe); err != nil {
		t.Fatal(err)
	}
	name = "新名称"
	var stored agent.Message
	if err := json.Unmarshal([]byte(scalar(t, w.Pool, "select data::text from messages where run_id=$1", r.ID)), &stored); err != nil {
		t.Fatal(err)
	}
	meta := stored.Content[0].Meta
	if meta == nil || meta.Label != "当时的名称" || meta.Summary != "问题" || meta.Kind != "read" {
		t.Fatal(meta)
	}
	result := agent.Message{Seq: 2, Role: agent.RoleToolResult, ToolCallID: "call", ToolName: "c__tool", ToolArgs: m.Content[0].Arguments, DurationMs: 22, Content: agent.Content{{Type: "text", Text: "完成"}}}
	execSQL(t, w.Pool, "alter table audit_logs add constraint reject_tool check (tool <> 'c__tool')")
	if err := w.recordMessage(t.Context(), r, result, describe); err == nil {
		t.Fatal("expected audit failure")
	}
	if n := scalar(t, w.Pool, "select count(*)::text from messages where run_id=$1", r.ID); n != "1" {
		t.Fatal("partial tool result")
	}
	execSQL(t, w.Pool, "alter table audit_logs drop constraint reject_tool")
	if err := w.recordMessage(t.Context(), r, result, describe); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, w.Pool, "select args->>'q' from audit_logs where run_id=$1 and duration_ms=22", r.ID); got != "问题" {
		t.Fatal(got)
	}
}

func TestServerSearchIsAudited(t *testing.T) {
	w, r := started(t)
	describe := func(string) ToolInfo {
		return ToolInfo{Label: "联网搜索", Desc: tooldesc.Desc{Kind: "read", Summary: "query"}}
	}
	m := agent.Message{Seq: 1, Role: agent.RoleAssistant, Content: agent.Content{
		{Type: agent.BlockServerToolCall, Name: "web_search", ID: "srv", Arguments: map[string]any{"query": "北京天气"}},
		{Type: agent.BlockServerToolResult, Name: "web_search", ID: "srv", Text: "1. 北京天气 https://w.example", Raw: []byte(`{"type":"web_search_tool_result"}`)},
		{Type: "text", Text: "晴"},
	}}
	if err := w.recordMessage(t.Context(), r, m, describe); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, w.Pool, "select args->>'query' || ' | ' || output from audit_logs where run_id=$1 and tool='web_search'", r.ID); got != "北京天气 | 1. 北京天气 https://w.example" {
		t.Fatal(got)
	}
	if got := scalar(t, w.Pool, "select data->'content'->0->'meta'->>'summary' from messages where run_id=$1", r.ID); got != "北京天气" {
		t.Fatal(got)
	}
}

// 回归：以前运行失败或被中止时，模型已经用 present_files 交付的文件也不发。
func TestFailedRunStillDeliversPresentedFiles(t *testing.T) {
	w, r := started(t)
	f, _, err := files.New(w.Pool, nil).SaveOutput(t.Context(), files.Scope{ConversationID: r.ConversationID, RunID: r.ID}, "outputs/report.xlsx", []byte("x"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.finish(t.Context(), r, NewWebSink(w.Pool, r.ConversationID, r.ID), agent.RunResult{Error: "model failed"}, []files.File{f}); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, w.Pool, "select status || ' ' || (select delivered::text from files where run_id=runs.id) from runs where id=$1", r.ID); got != "failed true" {
		t.Fatal(got)
	}
}

func TestDeliveryOfSameFileInTwoRuns(t *testing.T) {
	w, r := started(t)
	service := files.New(w.Pool, nil)
	deliver := func(r *run) {
		t.Helper()
		f, _, err := service.SaveOutput(t.Context(), files.Scope{ConversationID: r.ConversationID, RunID: r.ID}, "outputs/report.txt", []byte("report"), true)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.finish(t.Context(), r, NewWebSink(w.Pool, r.ConversationID, r.ID), agent.RunResult{}, []files.File{f}); err != nil {
			t.Fatal(err)
		}
	}
	deliver(r)
	ask(t, w, r.ConversationID, r.UserID, "再发一次")
	deliver(begin(t, w, r.ConversationID))
	if got := scalar(t, w.Pool, "select count(distinct run_id)::text from files where delivered"); got != "2" {
		t.Fatal(got)
	}
}
