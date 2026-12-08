package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Tool struct {
	Name        string
	Label       string
	Description string
	Parameters  map[string]any
	// 若设为 true，只要模型本轮调用了该工具，整批工具调用都会串行逐个执行（例如需要用户确认的工具）。
	Sequential bool
	Execute    func(ctx context.Context, args json.RawMessage) (Result, error)
}

type Result struct {
	Text string
	// 图片会随文本结果一起传给模型；Data 为 base64 编码。
	Images  []Image
	Details any
}

type Image struct {
	MimeType string
	Data     string
}

func Text(s string, details any) (Result, error) { return Result{Text: s, Details: details}, nil }

type Event struct {
	// 事件类型：text | thinking | tool_start | tool_end | compact_start | compact_end（压缩失败时 Output 为错误信息）
	Type string
	// text、thinking 事件中表示本次增量片段；text 事件同时通过 Text 携带当前消息截至目前的完整文本。
	Delta      string
	Text       string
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
	// 本次运行续接的上下文历史（见 LoadHistory），其中消息需已带有 Seq。
	History []Message
	Prompt  string
	// 当前已存储的最后一条消息的序号；本轮新产生的消息将从 Seq + 1 开始编号。
	Seq      int
	Room     Room
	MaxTurns int
	// 若设置了 Inbox，每轮工具调用结束后都会拉取用户在执行期间新发来的消息，并在下次调用模型前加入对话。
	// 若本轮即将结束（模型不再调用工具或步数已用完），则不再拉取，留待下一次独立运行处理。
	Inbox func() []string
	// 按事件发生顺序串行调用，不会并发触发。
	OnEvent   func(Event)
	OnMessage func(Message)
	// 当此前已通过 OnMessage 保存或作为历史加载的消息发生内容改写时（例如旧图片被清理）触发。调用方应同步替换持久化副本，确保下次运行与本次发送一致。
	OnRewrite func(Message)
}

type RunUsage struct {
	// Input 为未命中提供商缓存的输入 token 数；其余输入 token 分别记在 CacheRead 和 CacheWrite 中。
	Input       int     `json:"input"`
	Output      int     `json:"output"`
	CacheRead   int     `json:"cacheRead"`
	CacheWrite  int     `json:"cacheWrite"`
	TotalTokens int     `json:"totalTokens"`
	Cost        float64 `json:"cost"`
}

type RunResult struct {
	Text     string
	Messages []Message
	Usage    RunUsage
	Error    string
	Aborted  bool
}

// 新建智能体单次回复默认允许的最大模型调用轮数，足以支撑在沙箱电脑上生成并校验文件。
const DefaultMaxTurns = 60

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
			// 将收尾提示附在最后一条工具结果末尾，而不是单独插入一条 user 消息：既可随工具结果一起落库，也不会触发部分提供商对连续 user 消息的限制。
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
			// 步数耗尽时仍在调用工具：再追加一次模型调用要求立即停止并汇报进度，确保最终以助手回复而非工具结果收尾；此次即便返回工具调用也不会执行。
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
		// 压缩摘要本身也是一次模型调用，需要计入本次运行的用量统计。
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

// 距离步数上限还剩 fewTurnsLeft 轮时提醒模型开始收尾，以便主动交付阶段性成果，避免半途被强行打断。
const fewTurnsLeft = 5

const fewTurnsNote = "\n\n（系统提示：这次回复只剩 %d 步了。请尽快收尾：先把已经做好的成品交付，再说明完成了什么、还差什么。）"

const outOfTurns = "（系统提示：这次能用的步骤已经用完，不能再调用工具。请直接回复：已经完成了什么、还差什么、" +
	"做到一半的文件在哪里，以及员工接下来可以怎么让你继续。）"

// 执行单轮内的工具调用：除非其中包含需串行的工具，否则并发执行，并按原调用顺序返回结果。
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
