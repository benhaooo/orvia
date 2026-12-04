package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Tool is something the model can call: a name, a description and JSON Schema parameters (the same shape MCP
// uses), and the function that runs it.
type Tool struct {
	Name        string
	Label       string
	Description string
	Parameters  map[string]any
	// Sequential tools run alone: when the model calls one, the whole batch runs one by one (e.g. a confirmation).
	Sequential bool
	Execute    func(ctx context.Context, args json.RawMessage) (Result, error)
}

// Result is what a tool returns: text (and images) for the model, details for us.
type Result struct {
	Text string
	// Images are shown to the model with the text; Data is base64.
	Images  []Image
	Details any
}

// Image is a picture a tool hands to the model.
type Image struct {
	MimeType string
	Data     string
}

// Text is a Result with text only.
func Text(s string, details any) (Result, error) { return Result{Text: s, Details: details}, nil }

// Event is reported while a run is going, for streaming replies, the web and audit.
type Event struct {
	// text | thinking | tool_start | tool_end
	Type string
	// text, thinking: the new piece; text also carries the whole text of the current message.
	Delta string
	Text  string
	// tools
	ToolCallID string
	Name       string
	Args       any
	Output     string
	Details    any
	IsError    bool
	DurationMs int64
}

type RunOptions struct {
	Model   Model
	System  string
	Tools   []*Tool
	History []Message
	Prompt  string
	// MaxTurns bounds model calls in one run (default 30).
	MaxTurns int
	// OnEvent is called in order, never concurrently.
	OnEvent func(Event)
	// OnMessage is called with every finished message (the prompt, assistant turns, tool results) in order, so
	// callers can persist as they go.
	OnMessage func(Message)
}

// RunUsage sums a run's model calls.
type RunUsage struct {
	Input       int     `json:"input"`
	Output      int     `json:"output"`
	TotalTokens int     `json:"totalTokens"`
	Cost        float64 `json:"cost"`
}

type RunResult struct {
	// Text of the last assistant message.
	Text string
	// Messages added by this run, including the prompt.
	Messages []Message
	Usage    RunUsage
	Error    string
	Aborted  bool
}

// Run sends one prompt through the tool loop until the model stops calling tools. Cancelling ctx stops it.
func Run(ctx context.Context, o RunOptions) RunResult {
	maxTurns := o.MaxTurns
	if maxTurns <= 0 {
		maxTurns = 30
	}
	var mu sync.Mutex
	emit := func(e Event) {
		if o.OnEvent == nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		o.OnEvent(e)
	}
	var added []Message
	record := func(m Message) {
		added = append(added, m)
		if o.OnMessage != nil {
			o.OnMessage(m)
		}
	}

	tools := map[string]*Tool{}
	specs := make([]ToolSpec, 0, len(o.Tools))
	for _, t := range o.Tools {
		tools[t.Name] = t
		specs = append(specs, ToolSpec{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}

	record(UserMessage(o.Prompt))
	convo := append(append([]Message{}, o.History...), added[0])

	last := -1
	for turn := 0; turn < maxTurns; turn++ {
		if ctx.Err() != nil {
			break
		}
		text := ""
		am := o.Model.Stream(ctx, Request{System: o.System, Messages: convo, Tools: specs}, func(d Delta) {
			if d.Thinking {
				emit(Event{Type: "thinking", Delta: d.Text})
				return
			}
			text += d.Text
			emit(Event{Type: "text", Delta: d.Text, Text: text})
		})
		record(am)
		convo = append(convo, am)
		last = len(added) - 1
		if am.StopReason == StopError || am.StopReason == StopAborted {
			break
		}
		calls := am.ToolCalls()
		if len(calls) == 0 {
			break
		}
		for _, r := range execute(ctx, calls, tools, emit) {
			record(r)
			convo = append(convo, r)
		}
		if turn == maxTurns-1 && ctx.Err() == nil {
			// Out of turns while still working: one more call, told to stop and report, so the run ends with a
			// reply instead of a tool result. Its tool calls, if any, are not run.
			text := ""
			wrap := append(append([]Message{}, convo...), UserMessage(outOfTurns))
			am := o.Model.Stream(ctx, Request{System: o.System, Messages: wrap, Tools: specs}, func(d Delta) {
				if d.Thinking {
					return
				}
				text += d.Text
				emit(Event{Type: "text", Delta: d.Text, Text: text})
			})
			kept := Content{}
			for _, b := range am.Content {
				if b.Type != "toolCall" {
					kept = append(kept, b)
				}
			}
			am.Content = kept
			if am.StopReason == StopToolUse {
				am.StopReason = StopDone
			}
			if (am.StopReason == StopDone || am.StopReason == StopLength) && strings.TrimSpace(am.Text()) == "" {
				am.Content = append(am.Content, Block{Type: "text", Text: "这次能用的步骤用完了，事情还没做完。回复「继续」我接着做。"})
				emit(Event{Type: "text", Delta: am.Text(), Text: am.Text()})
			}
			record(am)
			last = len(added) - 1
		}
	}

	res := RunResult{Messages: added, Aborted: ctx.Err() != nil}
	for _, m := range added {
		if m.Role == RoleAssistant && m.Usage != nil {
			res.Usage.Input += m.Usage.Input
			res.Usage.Output += m.Usage.Output
			res.Usage.TotalTokens += m.Usage.TotalTokens
			res.Usage.Cost += m.Usage.Cost.Total
		}
	}
	if last >= 0 {
		lm := added[last]
		res.Text = lm.Text()
		if lm.StopReason == StopError {
			res.Error = lm.ErrorMessage
		}
		if lm.StopReason == StopAborted {
			res.Aborted = true
		}
	}
	return res
}

// outOfTurns asks the model to wrap up when a run used all its turns.
const outOfTurns = "（系统提示：这次能用的步骤已经用完，不能再调用工具。请直接回复：已经完成了什么、还差什么、" +
	"做到一半的文件在哪里，以及员工接下来可以怎么让你继续。）"

// execute runs one turn's tool calls, in parallel unless one of them is sequential, and returns their results in
// call order.
func execute(ctx context.Context, calls []Block, tools map[string]*Tool, emit func(Event)) []Message {
	sequential := false
	for _, c := range calls {
		if t := tools[c.Name]; t != nil && t.Sequential {
			sequential = true
		}
	}
	out := make([]Message, len(calls))
	run := func(i int) {
		c := calls[i]
		start := time.Now()
		emit(Event{Type: "tool_start", ToolCallID: c.ID, Name: c.Name, Args: c.Arguments})
		r, err := call(ctx, tools[c.Name], c)
		msg := Message{Role: RoleToolResult, ToolCallID: c.ID, ToolName: c.Name, Details: r.Details, Timestamp: now()}
		text := r.Text
		if err != nil {
			text, msg.IsError = err.Error(), true
			if msg.Details == nil {
				msg.Details = map[string]any{}
			}
		}
		msg.Content = Content{{Type: "text", Text: text}}
		if err == nil {
			for _, im := range r.Images {
				msg.Content = append(msg.Content, Block{Type: "image", Data: im.Data, MimeType: im.MimeType})
			}
		}
		out[i] = msg
		emit(Event{Type: "tool_end", ToolCallID: c.ID, Name: c.Name, Args: c.Arguments, Output: text, Details: msg.Details,
			IsError: msg.IsError, DurationMs: time.Since(start).Milliseconds()})
	}
	if sequential {
		for i := range calls {
			run(i)
		}
		return out
	}
	var wg sync.WaitGroup
	for i := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run(i)
		}()
	}
	wg.Wait()
	return out
}

func call(ctx context.Context, t *Tool, c Block) (r Result, err error) {
	if t == nil {
		return r, fmt.Errorf("Tool %s not found", c.Name)
	}
	if ctx.Err() != nil {
		return r, fmt.Errorf("aborted")
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("tool crashed: %v", p)
		}
	}()
	return t.Execute(ctx, json.RawMessage(argsJSON(c.Arguments)))
}
