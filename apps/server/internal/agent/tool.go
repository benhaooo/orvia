package agent

import (
	"context"
	"encoding/json"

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
