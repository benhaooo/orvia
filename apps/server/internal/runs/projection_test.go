package runs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/riverqueue/river"

	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/queue"
	"orvia/internal/platform/tooldesc"
)

func TestWorkerPersistsMergeAnchorsDespiteLiveWriteFailure(t *testing.T) {
	w, r := queuedRun(t)
	user := scalar(t, w.Pool, `insert into users(name) values('小王') returning id`)
	execSQL(t, w.Pool, "update runs set user_id=$1 where id=$2", user, r.ID)
	insert := func() string {
		row, err := w.q.InsertRun(t.Context(), query.InsertRunParams{ConversationID: r.ConversationID, AgentID: r.AgentID, UserID: &user, Prompt: "补充", Source: []byte(`{"type":"web"}`)})
		if err != nil {
			t.Error(err)
		}
		return row.ID
	}
	early := insert()
	execSQL(t, w.Pool, `alter table live_events add constraint reject_text check (type <> 'text')`)
	var calls atomic.Int32
	middle := make(chan string, 1)
	model := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			middle <- insert()
			_, _ = fmt.Fprint(rw, "data: "+`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"current_time","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		_, _ = fmt.Fprint(rw, "data: "+`{"choices":[{"delta":{"content":"完成"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer model.Close()
	addDefaultModel(t, w, model.URL)
	if err := w.Work(t.Context(), &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: r.ID}}); err != nil {
		t.Fatal(err)
	}
	assertState(t, w, r, StatusSucceeded, 1)
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
	for id, want := range map[string]string{early: "0", <-middle: "3"} {
		if got := scalar(t, w.Pool, "select merged_after_seq::text from runs where id=$1 and merged_into=$2", id, r.ID); got != want {
			t.Fatalf("anchor=%s want=%s", got, want)
		}
	}
	if got := scalar(t, w.Pool, "select count(*)::text from audit_logs where run_id=$1 and tool='current_time'", r.ID); got != "1" {
		t.Fatal(got)
	}
	if got := scalar(t, w.Pool, "select data->'content'->0->>'text' from messages where run_id=$1 and seq=5", r.ID); got != "完成" {
		t.Fatal(got)
	}
}

// 并入的消息在自己的事务里推送。推送还排着队时，要先等它们写完，否则消息会出现在前面的文字和工具之前。
func TestFlushWaitsForEarlierPushes(t *testing.T) {
	w, r := queuedRun(t)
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
	if got := scalar(t, w.Pool, "select string_agg(type, ' ' order by id) from live_events where run_id=$1", r.ID); got != "text put text put text put text put text put" {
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
	w, r := queuedRun(t)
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
	w, r := queuedRun(t)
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
	w, r := queuedRun(t)
	f, _, err := files.New(w.Pool, nil).SaveOutput(t.Context(), files.Scope{ConversationID: r.ConversationID, RunID: r.ID}, "outputs/report.xlsx", []byte("x"), true)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := w.start(t.Context(), r); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := w.finish(t.Context(), r, NewWebSink(w.Pool, r.ConversationID, r.ID), agent.RunResult{Error: "model failed"}, []files.File{f}); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, w.Pool, "select status || ' ' || (select delivered::text from files where run_id=runs.id) from runs where id=$1", r.ID); got != "failed true" {
		t.Fatal(got)
	}
}

func TestDeliveryOfSameFileInTwoRuns(t *testing.T) {
	w, r := queuedRun(t)
	service := files.New(w.Pool, nil)
	scope := files.Scope{ConversationID: r.ConversationID, RunID: r.ID}
	first, _, err := service.SaveOutput(t.Context(), scope, "outputs/report.txt", []byte("report"), true)
	if err != nil {
		t.Fatal(err)
	}
	deliver := func(r *run, f files.File) {
		t.Helper()
		if ok, err := w.start(t.Context(), r); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if err := w.finish(t.Context(), r, NewWebSink(w.Pool, r.ConversationID, r.ID), agent.RunResult{}, []files.File{f}); err != nil {
			t.Fatal(err)
		}
	}
	deliver(r, first)
	row, err := w.q.InsertRun(t.Context(), query.InsertRunParams{AgentID: r.AgentID, ConversationID: r.ConversationID, Prompt: "再发一次", Source: []byte(`{"type":"web"}`)})
	if err != nil {
		t.Fatal(err)
	}
	scope.RunID = row.ID
	second, _, err := service.SaveOutput(t.Context(), scope, "outputs/report.txt", []byte("report"), true)
	if err != nil {
		t.Fatal(err)
	}
	deliver(newRun(row), second)
	if got := scalar(t, w.Pool, "select count(distinct run_id)::text from files where delivered"); got != "2" {
		t.Fatal(got)
	}
}
