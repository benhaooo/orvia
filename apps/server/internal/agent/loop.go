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
	// text | thinking | tool_start | tool_end | compact_start | compact_end (compacting the conversation; Output
	// is the error when it failed)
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
	Model  Model
	System string
	Tools  []*Tool
	// History is what the run continues from (see LoadHistory); its messages carry their Seq.
	History []Message
	Prompt  string
	// Seq is the last stored message's seq: the run numbers its messages from the next one.
	Seq int
	// Room bounds a request: the conversation is compacted before it fills it.
	Room Room
	// MaxTurns bounds model calls in one run (default DefaultMaxTurns).
	MaxTurns int
	// Inbox, if set, is asked after each round of tool calls for messages the person sent meanwhile; they join the
	// conversation before the next model call, so the run can take them into account. Not asked when the run is
	// about to end (the model stopped calling tools, or the turns are used up): those wait for a run of their own.
	Inbox func() []string
	// OnEvent is called in order, never concurrently.
	OnEvent func(Event)
	// OnMessage is called with every finished message (the prompt, assistant turns, tool results) in order, so
	// callers can persist as they go.
	OnMessage func(Message)
	// OnRewrite is called with a message already handed to OnMessage (or loaded as history) whose content changed:
	// old pictures were taken out. Callers replace their copy, so the next run continues from the same messages.
	OnRewrite func(Message)
}

// RunUsage sums a run's model calls.
type RunUsage struct {
	// Input is prompt tokens not read from the provider's cache; CacheRead and CacheWrite are the rest.
	Input       int     `json:"input"`
	Output      int     `json:"output"`
	CacheRead   int     `json:"cacheRead"`
	CacheWrite  int     `json:"cacheWrite"`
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

// DefaultMaxTurns is a new agent's limit on model calls per reply: enough for making and checking a file on the
// computer.
const DefaultMaxTurns = 60

// Run sends one prompt through the tool loop until the model stops calling tools. Cancelling ctx stops it.
func Run(ctx context.Context, o RunOptions) RunResult {
	maxTurns := o.MaxTurns
	if maxTurns <= 0 {
		maxTurns = DefaultMaxTurns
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
	seq := o.Seq
	// record numbers a finished message, keeps it and hands it to the caller; the numbered copy is the one to use.
	record := func(m Message) Message {
		seq++
		m.Seq = seq
		added = append(added, m)
		if o.OnMessage != nil {
			o.OnMessage(m)
		}
		return m
	}

	tools := map[string]*Tool{}
	specs := make([]ToolSpec, 0, len(o.Tools))
	for _, t := range o.Tools {
		tools[t.Name] = t
		specs = append(specs, ToolSpec{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}

	prompt := record(UserMessage(o.Prompt))
	convo := append(append([]Message{}, o.History...), prompt)

	// prepare runs before each model call: compact when the request would take too much room, and take out old
	// pictures when there are too many.
	cmp := newCompactor(o.Model, o.Room, o.History)
	compactions := 0
	prepare := func() {
		if cmp.due(o.System, specs, convo) {
			compactions++
			id := fmt.Sprintf("compact-%d", compactions)
			emit(Event{Type: "compact_start", ToolCallID: id, Name: "compact"})
			start := time.Now()
			next, err := cmp.compact(ctx, convo, record)
			e := Event{Type: "compact_end", ToolCallID: id, Name: "compact", DurationMs: time.Since(start).Milliseconds()}
			if err != nil {
				e.IsError, e.Output = true, err.Error()
			} else {
				convo = next
			}
			emit(e)
		}
		if trimmed, changed := trimImages(convo); len(changed) > 0 {
			convo = trimmed
			for _, i := range changed {
				if o.OnRewrite != nil {
					o.OnRewrite(convo[i])
				}
			}
		}
	}
	// ask makes one model call with convo (plus extra).
	ask := func(extra []Message, onDelta func(Delta)) Message {
		prepare()
		msgs := append(append([]Message{}, convo...), extra...)
		return o.Model.Stream(ctx, Request{System: o.System, Messages: msgs, Tools: specs}, onDelta)
	}

	last := -1
	for turn := 0; turn < maxTurns; turn++ {
		if ctx.Err() != nil {
			break
		}
		text := ""
		am := ask(nil, func(d Delta) {
			if d.Thinking {
				emit(Event{Type: "thinking", Delta: d.Text})
				return
			}
			text += d.Text
			emit(Event{Type: "text", Delta: d.Text, Text: text})
		})
		am = record(am)
		convo = append(convo, am)
		last = len(added) - 1
		if am.StopReason == StopError || am.StopReason == StopAborted {
			break
		}
		calls := am.ToolCalls()
		if len(calls) == 0 {
			break
		}
		results := execute(ctx, calls, tools, emit)
		if left := maxTurns - turn - 1; left == fewTurnsLeft && maxTurns > 2*fewTurnsLeft {
			// Told with the last result rather than as a message of its own: it is stored with it, and no provider
			// minds an extra line in a tool result.
			last := &results[len(results)-1]
			last.Content = append(Content{}, last.Content...)
			last.Content = append(last.Content, Block{Type: "text", Text: fmt.Sprintf(fewTurnsNote, left)})
		}
		for _, r := range results {
			convo = append(convo, record(r))
		}
		if o.Inbox != nil && turn < maxTurns-1 && ctx.Err() == nil {
			for _, text := range o.Inbox() {
				convo = append(convo, record(UserMessage(text)))
			}
		}
		if turn == maxTurns-1 && ctx.Err() == nil {
			// Out of turns while still working: one more call, told to stop and report, so the run ends with a
			// reply instead of a tool result. Its tool calls, if any, are not run.
			text := ""
			am := ask([]Message{UserMessage(outOfTurns)}, func(d Delta) {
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
		// A compaction's summary is a model call too.
		if (m.Role == RoleAssistant || m.Role == RoleCompaction) && m.Usage != nil {
			res.Usage.Input += m.Usage.Input
			res.Usage.Output += m.Usage.Output
			res.Usage.CacheRead += m.Usage.CacheRead
			res.Usage.CacheWrite += m.Usage.CacheWrite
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

// fewTurnsLeft model calls before the end, the model is told to start wrapping up, so it hands over what it has
// instead of being stopped mid-way.
const fewTurnsLeft = 5

const fewTurnsNote = "\n\n（系统提示：这次回复只剩 %d 步了。请尽快收尾：先把已经做好的成品交付，再说明完成了什么、还差什么。）"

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
