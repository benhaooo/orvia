package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	out, _ := execute(t.Context(), calls, map[string]*Tool{"par": par, "seq": seq}, func(e Event) {
		if e.Type == "tool_start" {
			started += e.ToolCallID
		}
	}, nil)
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
	out, _ := execute(t.Context(), []Block{{Type: "toolCall", ID: "1", Name: "ui"}}, tools, func(Event) {}, nil)
	const want = "Tool ui not found. Available tools: bash, search"
	if got := out[0].Content[0].Text; !out[0].IsError || got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// ledger 按发生的先后记下一批调用里的每件事。
type ledger struct {
	mu   sync.Mutex
	list []string
}

func (l *ledger) add(what string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, what)
}

func (l *ledger) take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := strings.Join(l.list, " ")
	l.list = nil
	return out
}

func block(id, name string) Block {
	return Block{Type: "toolCall", ID: id, Name: name, Arguments: map[string]any{"id": id}}
}

func outputs(list []Message) string {
	out := make([]string, len(list))
	for i, m := range list {
		out[i] = m.ToolCallID + "=" + m.Text()
		if m.IsError {
			out[i] += "!"
		}
	}
	return strings.Join(out, " ")
}

// batchTools 是各种工具：read 可以并发，write 单独执行，send 要确认。
// send 的 ID 以 x 开头时准备出错，以 f 开头时执行失败，以 p 开头时执行到一半崩溃。
func batchTools(l *ledger) map[string]*Tool {
	id := func(args json.RawMessage) string {
		var p struct{ ID string }
		_ = json.Unmarshal(args, &p)
		return p.ID
	}
	plain := func(_ context.Context, args json.RawMessage) (Result, error) {
		l.add(id(args))
		return Text("ok", nil)
	}
	return map[string]*Tool{
		"read":  {Name: "read", Execute: plain},
		"write": {Name: "write", Sequential: true, Execute: plain},
		"send": {Name: "send", Sequential: true, Prepare: func(_ context.Context, args json.RawMessage) (*Proposal, error) {
			id := id(args)
			if strings.HasPrefix(id, "x") {
				return nil, errors.New("找不到收件人")
			}
			return &Proposal{Title: "发送", Body: id, Run: func(context.Context) (Result, string, error) {
				l.add("发" + id)
				switch id[0] {
				case 'f':
					return Result{}, "群已解散", errors.New("发送失败")
				case 'p':
					panic("boom")
				}
				return Result{Text: "已发送"}, "已发给" + id, nil
			}}, nil
		}},
		"locked": {Name: "locked", Execute: func(context.Context, json.RawMessage) (Result, error) {
			return Result{}, fmt.Errorf("读取：%w", &UnauthorizedError{Target: "wiki", System: "知识库"})
		}},
		"locked_send": {Name: "locked_send", Prepare: func(context.Context, json.RawMessage) (*Proposal, error) {
			return nil, &UnauthorizedError{Target: "feishu", System: "飞书"}
		}},
	}
}

func TestOneConfirmationForASegment(t *testing.T) {
	l := &ledger{}
	reads := make(chan struct{})
	tools := batchTools(l)
	read := tools["read"].Execute
	tools["read"].Execute = func(ctx context.Context, args json.RawMessage) (Result, error) {
		if strings.Contains(string(args), "r1") {
			reads <- struct{}{}
			return Text("ok", nil)
		}
		return read(ctx, args)
	}
	confirm := func(_ context.Context, c Confirmation) (func(int, bool, string), string, error) {
		what := []string{"问"}
		for _, call := range c.Calls {
			what = append(what, call.ID, call.Title, call.Body)
		}
		l.add(strings.Join(what, "") + "<" + c.AfterCallID)
		if c.AfterCallID == "r2" {
			// 排在前面的只读调用不等确认：员工还没答复，它就已经在执行。
			<-reads
		}
		return func(i int, ok bool, shown string) { l.add(fmt.Sprintf("报告%d%v%s", i, ok, shown)) }, "", nil
	}
	// 两段：写之前的一起问，准备出错的不进卡片；写之后只剩一个，单独问。r2 排在发送后面，等它们都发完才读。
	calls := []Block{
		block("r1", "read"), block("a", "send"), block("x", "send"), block("f", "send"), block("p", "send"), block("b", "send"), block("r2", "read"),
		block("w", "write"), block("c", "send"),
	}
	results, missing := execute(t.Context(), calls, tools, func(e Event) { l.add("开始" + e.ToolCallID) }, confirm)
	const want = "开始r1 开始a 开始x 开始f 开始p 开始b 开始r2 问a发送af发送fp发送pb发送b<r2 " +
		"发a 报告0true已发给a 发f 报告1false群已解散 发p 报告2false 发b 报告3true已发给b r2 开始w w 开始c 问c发送c<c 发c 报告0true已发给c"
	if got := l.take(); got != want {
		t.Errorf("happened:\n%s\nwant:\n%s", got, want)
	}
	if got := outputs(results); got != "r1=ok a=已发送 x=找不到收件人! f=发送失败! p=tool crashed: boom! b=已发送 r2=ok w=ok c=已发送" || len(missing) != 0 {
		t.Errorf("results: %s, missing %v", got, missing)
	}
}

func TestWithoutConsentNothingRuns(t *testing.T) {
	l := &ledger{}
	calls := []Block{block("a", "send"), block("r", "read"), block("b", "send")}
	results, _ := execute(t.Context(), calls, batchTools(l), func(Event) {}, func(context.Context, Confirmation) (func(int, bool, string), string, error) {
		return nil, "员工没有同意", nil
	})
	if got := outputs(results) + " | " + l.take(); got != "a=员工没有同意 r=ok b=员工没有同意 | r" {
		t.Error(got)
	}
	results, _ = execute(t.Context(), calls[:1], batchTools(l), func(Event) {}, func(context.Context, Confirmation) (func(int, bool, string), string, error) {
		return nil, "", errors.New("写不进数据库")
	})
	if got := outputs(results) + l.take(); got != "a=写不进数据库!" {
		t.Error(got)
	}
	// 全部准备出错时不用问。
	results, _ = execute(t.Context(), []Block{block("x", "send")}, batchTools(l), func(Event) {}, nil)
	if got := outputs(results); got != "x=找不到收件人!" {
		t.Error(got)
	}
}

// 同意之后、执行完之前停止：剩下的不再执行，卡片上写明。
func TestStopBetweenConfirmedCalls(t *testing.T) {
	l := &ledger{}
	ctx, stop := context.WithCancel(t.Context())
	results, _ := execute(ctx, []Block{block("a", "send"), block("b", "send")}, batchTools(l), func(Event) {}, func(context.Context, Confirmation) (func(int, bool, string), string, error) {
		return func(i int, ok bool, shown string) {
			l.add(fmt.Sprintf("%d%v%s", i, ok, shown))
			stop()
		}, "", nil
	})
	if got := outputs(results) + " | " + l.take(); got != "a=已发送 b=aborted! | 发a 0true已发给a 1false已停止，没有执行" {
		t.Error(got)
	}
}

// 缺少授权时，这一批照样做完，但不再调用模型，由系统写最后一段文字。
func TestMissingAuthorizationEndsTheRun(t *testing.T) {
	l := &ledger{}
	var list []*Tool
	for _, tool := range batchTools(l) {
		list = append(list, tool)
	}
	m := &scripted{turn: func(int, Request) Message {
		return Message{Role: RoleAssistant, StopReason: StopToolUse, Content: Content{block("1", "locked"), block("2", "locked_send"), block("3", "locked"), block("a", "send"), block("r", "read")}}
	}}
	asked := 0
	rec := &recorder{}
	o := rec.opts(m, list...)
	o.Inbox = func() []string { t.Error("took more messages"); return nil }
	o.Confirm = func(context.Context, Confirmation) (func(int, bool, string), string, error) {
		return func(int, bool, string) {}, "", nil
	}
	o.OnUnauthorized = func(missing []*UnauthorizedError) (string, error) {
		asked++
		if len(missing) != 2 || missing[0].Target != "wiki" || missing[1].System != "飞书" {
			t.Errorf("missing %+v", missing)
		}
		return "需要先授权", nil
	}
	res := Run(t.Context(), o)
	if m.n != 1 || asked != 1 || res.Text != "需要先授权" || res.Error != "" || len(res.Unauthorized) != 2 {
		t.Fatalf("%d model calls, asked %d times, %+v", m.n, asked, res)
	}
	if got := outputs(rec.messages[2:7]); got != "1=读取：没有执行：员工还没有授权使用「知识库」。! 2=没有执行：员工还没有授权使用「飞书」。! 3=读取：没有执行：员工还没有授权使用「知识库」。! a=已发送 r=ok" {
		t.Error(got)
	}
	last := rec.messages[len(rec.messages)-1]
	e := rec.events[len(rec.events)-1]
	if last.Role != RoleAssistant || last.StopReason != StopDone || e.Type != "text" || e.Text != "需要先授权" || e.Seq != last.Seq {
		t.Fatalf("last message %+v, last event %+v", last, e)
	}
	if got := PrepareHistory(rec.messages); len(got) != len(rec.messages) {
		t.Fatalf("history drops %d messages", len(rec.messages)-len(got))
	}
}

// 没能记下在等哪些授权时，这次运行失败，不能当作正常停下。
func TestFailingToAskForAuthorizationFailsTheRun(t *testing.T) {
	m := &scripted{turn: func(int, Request) Message {
		return Message{Role: RoleAssistant, StopReason: StopToolUse, Content: Content{block("1", "locked")}}
	}}
	rec := &recorder{}
	o := rec.opts(m, batchTools(&ledger{})["locked"])
	o.OnUnauthorized = func([]*UnauthorizedError) (string, error) { return "", errors.New("写不进数据库") }
	res := Run(t.Context(), o)
	if res.Error != "写不进数据库" || len(res.Unauthorized) != 0 || res.Text != "" || m.n != 1 || rec.messages[len(rec.messages)-1].Role != RoleToolResult {
		t.Fatalf("%d model calls, %+v", m.n, res)
	}
}

// 员工在这一批执行期间停止时，按停止收尾，不再请他授权。
func TestStoppedRunDoesNotAskForAuthorization(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	locked := &Tool{Name: "locked", Execute: func(context.Context, json.RawMessage) (Result, error) {
		stop()
		return Result{}, &UnauthorizedError{Target: "wiki", System: "知识库"}
	}}
	m := &scripted{turn: func(int, Request) Message {
		return Message{Role: RoleAssistant, StopReason: StopToolUse, Content: Content{block("1", "locked")}}
	}}
	res := Run(ctx, RunOptions{Model: m, Tools: []*Tool{locked}, OnUnauthorized: func([]*UnauthorizedError) (string, error) {
		t.Error("asked")
		return "", nil
	}})
	if !res.Aborted || len(res.Unauthorized) != 0 {
		t.Fatalf("%+v", res)
	}
}
