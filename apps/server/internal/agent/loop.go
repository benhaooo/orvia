package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"orvia/internal/platform/tooldesc"
)

type Tool struct {
	Name string
	// 下面四项展示给人看，不发给模型：时间线、飞书卡片和审计日志都用它们，别处不按工具名另写。
	Label string
	// 决定图标和智能体形象的动作；空表示普通工具。
	Kind tooldesc.Kind
	// 从参数得出一句摘要，例如搜索词、文件名；nil 表示没有摘要。
	Summary func(args map[string]any) string
	// 工具所属的连接器；不是连接器工具时为 nil。
	ConnectorID *string

	Description string
	Parameters  map[string]any
	// 若设为 true，该调用在同一批里单独执行：等排在它前面的调用都结束才开始，排在它后面的调用等它结束才开始
	// （例如修改沙箱状态的工具）。需要确认的工具不看这一项，见 execute。
	Sequential bool
	// 步数用完后的最后一次回复里仍会执行（例如交付文件）；其余工具调用在那次回复里被丢弃。
	Wrapup bool

	// Execute 和 Prepare 只填一个。缺少员工本人的授权时，两者都返回 *UnauthorizedError。
	Execute func(ctx context.Context, args json.RawMessage) (Result, error)
	// Prepare 用于执行前要员工确认的工具：检查参数、找到收件人，返回要确认什么、同意后做什么。这时还不能有副作用。
	Prepare func(ctx context.Context, args json.RawMessage) (*Proposal, error)
}

// Proposal 是一次等员工同意的调用。
type Proposal struct {
	// 给员工看的标题和内容，内容是 Markdown。
	Title, Body string
	// 员工同意后执行。shown 是执行结果，写在确认卡片上给员工看。
	Run func(ctx context.Context) (r Result, shown string, err error)
}

// UnauthorizedError 表示工具缺少员工本人的授权，没有执行。这次回复到此为止，不再交给模型，见 RunOptions.OnUnauthorized。
type UnauthorizedError struct {
	// 要授权的系统，取值由工具决定，例如连接器的 ID。
	Target string
	// 给员工看的系统名。
	System string
	// 给员工的补充说明，可以为空。
	Hint string
}

func (e *UnauthorizedError) Error() string {
	return "没有执行：员工还没有授权使用「" + e.System + "」。"
}

// WebSearch 只有名称和展示信息，不能执行：搜索在模型服务里进行，见 RunOptions.WebSearch。
var WebSearch = &Tool{Name: "web_search", Label: "联网搜索", Kind: tooldesc.KindRead, Summary: tooldesc.Arg("query")}

// 摘要最多这么多字。
const maxSummary = 80

// meta 是工具一次调用的展示信息。
func (t *Tool) meta(args map[string]any) ToolMeta {
	m := ToolMeta{Label: t.Label, Kind: t.Kind, ConnectorID: t.ConnectorID}
	if t.Summary != nil {
		m.Summary = tooldesc.Cut(t.Summary(args), maxSummary)
	}
	return m
}

// describe 给一条模型消息里的每个调用填上展示信息。模型写错工具名时，名称就是它写的那个。
func describe(content Content, tools map[string]*Tool) {
	for i := range content {
		b := &content[i]
		t := tools[b.Name]
		switch {
		case b.Type == BlockServerToolCall:
			t = WebSearch
		case b.Type != "toolCall":
			continue
		case t == nil:
			t = &Tool{Label: b.Name}
		}
		b.Meta = t.meta(b.Arguments)
	}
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
	Delta string
	Text  string
	// text 事件所属消息的序号，以及这条消息里在它之前有几次服务端工具调用。
	Seq        int
	Part       int
	ToolCallID string
	Name       string
	// tool_start 和 tool_end 有；联网搜索的 tool_end 没有摘要，因为结果里不带参数。
	Meta       ToolMeta
	Output     string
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
	// 打开模型服务自带的联网搜索，搜索在模型服务端执行，调用和结果记在 assistant 消息里。
	WebSearch bool
	// 若设置了 Inbox，每轮工具调用结束后都会拉取用户在执行期间新发来的消息，并在下次调用模型前加入对话。
	// 若本轮即将结束（模型不再调用工具或步数已用完），则不再拉取，留待下一次独立运行处理。
	Inbox func() []string
	// 有工具要员工确认（填了 Prepare）时必填。
	Confirm ConfirmFunc
	// 一批调用里有几个系统缺少员工本人的授权时，在这一批都结束后调用，返回写给员工的最后一段文字，回复随之结束。
	// 同一个系统只出现一次。工具可能返回 *UnauthorizedError 时必填。
	OnUnauthorized func(missing []*UnauthorizedError) string
	// 按事件发生顺序串行调用，不会并发触发。
	OnEvent   func(Event)
	OnMessage func(Message) error
	// 会话的图片水位线：History 中 Seq 小于它的消息，图片在发给模型前替换为占位文本，存储的消息不改。
	ImagePrunedBefore int
	// 图片过多时清理旧图，以新水位线调用。调用方需持久化水位线并在下次运行传回 ImagePrunedBefore，确保发送内容与本次一致；返回错误时本次运行失败。
	OnImagePrune func(beforeSeq int) error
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
	// 不为空表示因为缺少这些授权而结束。
	Unauthorized []*UnauthorizedError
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
	var res RunResult
	record := func(m *Message) error {
		m.Seq = o.Seq + len(res.Messages) + 1
		if o.OnMessage != nil {
			if err := o.OnMessage(*m); err != nil {
				return fmt.Errorf("save %s message %d: %w", m.Role, m.Seq, err)
			}
		}
		res.Messages = append(res.Messages, *m)
		if u := m.Usage; u != nil && (m.Role == RoleAssistant || m.Role == RoleCompaction) {
			res.Usage.Input += u.Input
			res.Usage.Output += u.Output
			res.Usage.CacheRead += u.CacheRead
			res.Usage.CacheWrite += u.CacheWrite
			res.Usage.TotalTokens += u.TotalTokens
			res.Usage.Cost += u.Cost.Total
		}
		return nil
	}
	failed := func(err error) RunResult {
		res.Error = err.Error()
		return res
	}

	tools := map[string]*Tool{}
	specs := make([]ToolSpec, 0, len(o.Tools))
	for _, t := range o.Tools {
		tools[t.Name] = t
		specs = append(specs, ToolSpec{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}
	prompt := UserMessage(o.Prompt)
	if err := record(&prompt); err != nil {
		return failed(err)
	}
	convo := append(dropImagesBefore(o.History, o.ImagePrunedBefore), prompt)

	cmp := newCompactor(o.Model, o.Room, o.History)
	compactions := 0
	prepare := func() error {
		if cmp.due(o.System, specs, convo) {
			compactions++
			id := fmt.Sprintf("compact-%d", compactions)
			emit(Event{Type: "compact_start", ToolCallID: id, Name: "compact"})
			start := time.Now()
			marker, tail, err := cmp.summary(ctx, convo)
			e := Event{Type: "compact_end", ToolCallID: id, Name: "compact", DurationMs: time.Since(start).Milliseconds()}
			if err != nil {
				e.IsError, e.Output = true, err.Error()
			} else {
				marker.ToolCallID, marker.DurationMs = id, e.DurationMs
				if err := record(&marker); err != nil {
					return err
				}
				cmp.seq = marker.Seq
				convo = withSummary(marker, tail)
			}
			emit(e)
		}
		if trimmed, before := trimImages(convo); before > 0 {
			if o.OnImagePrune != nil {
				if err := o.OnImagePrune(before); err != nil {
					return fmt.Errorf("prune images before %d: %w", before, err)
				}
			}
			convo = trimmed
		}
		return nil
	}
	ask := func(extra ...Message) (Message, error) {
		if err := prepare(); err != nil {
			return Message{}, err
		}
		msgs := append(append([]Message{}, convo...), extra...)
		text, part := "", 0
		am := o.Model.Stream(ctx, Request{System: o.System, Messages: msgs, Tools: specs, WebSearch: o.WebSearch}, func(d Delta) {
			// 服务端工具（联网搜索）在流式回复中途开始和结束，按普通工具的开始、结束事件推给界面。
			switch b := d.Server; {
			case b != nil && b.Type == BlockServerToolCall:
				part++
				emit(Event{Type: "tool_start", ToolCallID: b.ID, Name: b.Name, Meta: WebSearch.meta(b.Arguments)})
			case b != nil:
				emit(Event{Type: "tool_end", ToolCallID: b.ID, Name: b.Name, Meta: WebSearch.meta(nil), Output: b.Text, IsError: b.IsError, DurationMs: b.DurationMs})
			case d.Thinking:
				emit(Event{Type: "thinking", Delta: d.Text})
			default:
				text += d.Text
				emit(Event{Type: "text", Seq: o.Seq + len(res.Messages) + 1, Part: part, Delta: d.Text, Text: text})
			}
		})
		describe(am.Content, tools)
		return am, nil
	}

	var last Message
	for turn := 0; turn < maxTurns; turn++ {
		if ctx.Err() != nil {
			break
		}
		am, err := ask()
		if err != nil {
			return failed(err)
		}
		if err := record(&am); err != nil {
			return failed(err)
		}
		convo = append(convo, am)
		last = am
		if am.StopReason == StopError || am.StopReason == StopAborted {
			break
		}
		calls := am.ToolCalls()
		if len(calls) == 0 {
			break
		}
		results, missing := execute(ctx, calls, tools, emit, o.Confirm)
		if left := maxTurns - turn - 1; left == fewTurnsLeft && maxTurns > 2*fewTurnsLeft {
			// 将收尾提示附在最后一条工具结果末尾，而不是单独插入一条 user 消息：既可随工具结果一起落库，也不会触发部分提供商对连续 user 消息的限制。
			last := &results[len(results)-1]
			last.Content = append(Content{}, last.Content...)
			last.Content = append(last.Content, Block{Type: "text", Text: fmt.Sprintf(fewTurnsNote, left)})
		}
		for _, r := range results {
			if err := record(&r); err != nil {
				return failed(err)
			}
			// 快照从工具结果恢复完成状态。先提交消息，再让在线客户端收到结束事件。
			emit(Event{Type: "tool_end", ToolCallID: r.ToolCallID, Name: r.ToolName, Meta: r.Call.Meta, Output: r.Content[0].Text, IsError: r.IsError, DurationMs: r.DurationMs})
			convo = append(convo, r)
		}
		if len(missing) > 0 && ctx.Err() == nil {
			// 由系统写最后一段文字。它也存成模型的回复，因为之后的请求里，工具结果后面要先有回复，再接员工的消息。
			text := o.OnUnauthorized(missing)
			am := Message{Role: RoleAssistant, Content: Content{{Type: "text", Text: text}}, StopReason: StopDone, Timestamp: now()}
			emit(Event{Type: "text", Seq: o.Seq + len(res.Messages) + 1, Delta: text, Text: text})
			if err := record(&am); err != nil {
				return failed(err)
			}
			last, res.Unauthorized = am, missing
			break
		}
		if o.Inbox != nil && turn < maxTurns-1 && ctx.Err() == nil {
			for _, text := range o.Inbox() {
				m := UserMessage(text)
				if err := record(&m); err != nil {
					return failed(err)
				}
				convo = append(convo, m)
			}
		}
		if turn == maxTurns-1 && ctx.Err() == nil {
			// 步数耗尽时仍在调用工具：再追加一次模型调用要求收尾并汇报进度。这次回复里只执行收尾工具（如交付文件），其余工具调用丢弃。
			am, err := ask(UserMessage(outOfTurnsNote(o.Tools)))
			if err != nil {
				return failed(err)
			}
			kept, part := Content{}, 0
			for _, b := range am.Content {
				if b.Type == BlockServerToolCall {
					part++
				}
				if b.Type != "toolCall" || (tools[b.Name] != nil && tools[b.Name].Wrapup) {
					kept = append(kept, b)
				}
			}
			am.Content = kept
			calls := am.ToolCalls()
			if am.StopReason == StopToolUse && len(calls) == 0 {
				am.StopReason = StopDone
			}
			if am.StopReason != StopError && am.StopReason != StopAborted && strings.TrimSpace(am.Text()) == "" {
				am.Content = append(am.Content, Block{Type: "text", Text: outOfTurnsText})
				emit(Event{Type: "text", Seq: o.Seq + len(res.Messages) + 1, Part: part, Delta: outOfTurnsText, Text: am.Text()})
			}
			if err := record(&am); err != nil {
				return failed(err)
			}
			last = am
			// 回复文字已经写好，收尾工具的结果不再交给模型，运行以工具结果结束。
			results, _ := execute(ctx, calls, tools, emit, o.Confirm)
			for _, r := range results {
				if err := record(&r); err != nil {
					return failed(err)
				}
				emit(Event{Type: "tool_end", ToolCallID: r.ToolCallID, Name: r.ToolName, Meta: r.Call.Meta, Output: r.Content[0].Text, IsError: r.IsError, DurationMs: r.DurationMs})
			}
		}
	}

	res.Aborted = ctx.Err() != nil || last.StopReason == StopAborted
	res.Text = last.Text()
	if last.StopReason == StopError {
		res.Error = last.ErrorMessage
	}
	return res
}

// 距离步数上限还剩 fewTurnsLeft 轮时提醒模型开始收尾，以便主动交付阶段性成果，避免半途被强行打断。
const fewTurnsLeft = 5

const fewTurnsNote = "\n\n（系统提示：这次回复只剩 %d 步了。请尽快收尾：先把已经做好的成品交付，再说明完成了什么、还差什么。）"

// 步数用完而模型什么都没写时，代它告诉员工。
const outOfTurnsText = "这次能用的步骤用完了，事情还没做完。回复「继续」我接着做。"

// 步数用完时追加的收尾要求；智能体有收尾工具（如交付文件）时提示它在这次回复里一并调用。
func outOfTurnsNote(tools []*Tool) string {
	var names []string
	for _, t := range tools {
		if t.Wrapup {
			names = append(names, t.Name)
		}
	}
	if len(names) == 0 {
		return "（系统提示：这次的步数已经用完，这是最后一次回复。直接写总结：完成了什么、还差什么。）"
	}
	return "（系统提示：这次的步数已经用完，这是最后一次回复。已经做好的成果用 " + strings.Join(names, "、") +
		" 交给员工，同时写总结：完成了什么、还差什么。）"
}
