package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// 长对话压缩策略：当下次请求接近可用上下文上限时，由模型对除最近几轮外的历史内容生成摘要，之后从该摘要与保留的最近几轮继续执行。
// 可用上限取模型上下文窗口减去最大输出长度，同时不超过压缩阈值：模型在超长上下文下的表现往往不如窗口标称值，且每一步都会全量重传历史。
// 触发判断完全依赖提供商返回的 token 计数；由于各家「过长」报错格式不一，这里不在超限后兜底重试，而是在发送前主动截断。
// 摘要会作为 compaction 消息持久化，后续运行也会从它续接。在下次压缩之前，每次请求的前缀保持不变，从而维持提供商的 prompt cache 命中率。
//
// 图片单独清理：当对话中累计图片过多或体积过大时，移除较早的图片（保留附带文件路径的文本说明）。存储的消息不改写，
// 而是把会话的图片水位线前移，之后每次运行按水位线把更早消息里的图片替换为同样的占位文本，确保后续请求发送一致内容。
// 由于清理会使前序缓存失效一次，因此仅在超过阈值时一次性集中清理。
const (
	DefaultContextWindow = 128_000
	// 模型未单独设置压缩上限时，触发压缩前的最大可用请求容量。
	DefaultCompactLimit = 200_000
	defaultOutput       = 8192
	compactAt           = 0.8
	// 摘要后最多保留 keepRounds 轮（一轮指一条用户消息，或一次模型回复及其工具结果），前提是总体积不超过可用空间的 keepShare；至少保留最后一轮。
	keepRounds = 3
	keepShare  = 0.25

	imageLimit      = 20
	imageBytesLimit = 20 << 20
	imageKeep       = 6
	imageTokens     = 1600
)

const summaryIntro = "（系统提示：之前的对话太长，已整理成下面的摘要，最近几轮的原文在摘要后面。需要细节时，可以重新查看摘要里提到的文件。）\n\n<summary>\n"

const imageDropped = "（这张图片已从上下文移除以节省空间。需要再看的话，用 view 重新打开上面的文件。）"

const compactSystem = "你负责把智能体和员工的对话整理成一份交接摘要。摘要会替换掉原来的对话，之后智能体只能看到这份摘要和最近几轮原文，" +
	"所以继续工作需要的一切都要写进去。只输出摘要正文。"

const compactAsk = `上面是到目前为止的对话记录（较长的工具输出已截断）。请写一份摘要，按下面几部分组织，没有内容的写「无」：
1. 员工的目标和要求：格式、风格、对象等具体要求，员工表达过的偏好和否定过的做法；员工最近一条消息原文照录
2. 已经完成的事：做了什么，得出了什么结论
3. 文件：创建或修改过的文件的完整路径，各是什么内容，是否已经交付给员工
4. 重要的信息：查到的数据、人名、链接、编号和做过的决定，关键数字和名称原样保留
5. 当前进度和下一步：正在做什么，还差什么，接下来具体要做什么
6. 遇到的问题：报错和已经试过的办法
写具体，不要泛泛而谈，不超过 2000 字。`

var errNothingToCompact = errors.New("对话太短，没有可以整理的内容")

type compactor struct {
	model Model
	room  int
	// 最近一次压缩消息的 seq：在此之前上报的 usage 对应的是已被压缩掉的旧上下文，不能再用于估算。
	seq int
}

// 触发压缩前单次请求可用的上下文预算，字段为 0 时使用默认值。
type Room struct {
	Window, MaxOutput, Limit int
}

func (r Room) tokens() int {
	window, output, limit := r.Window, r.MaxOutput, r.Limit
	if window <= 0 {
		window = DefaultContextWindow
	}
	if output <= 0 {
		output = defaultOutput
	}
	if limit <= 0 {
		limit = DefaultCompactLimit
	}
	return max(min(window-output, limit), 1000)
}

func newCompactor(model Model, room Room, history []Message) *compactor {
	c := &compactor{model: model, room: room.tokens()}
	for _, m := range history {
		c.seq = max(c.seq, m.Compacted)
	}
	return c
}

// 判断下次请求是否达到压缩阈值，且保留轮次之前确实有足够的历史值得摘要；若 system prompt 和工具定义本身已占满窗口，压缩也腾不出空间。
func (c *compactor) due(system string, specs []ToolSpec, convo []Message) bool {
	n := c.promptSize(system, specs, convo)
	if n < 0 || float64(n) < compactAt*float64(c.room) {
		return false
	}
	j := c.tailStart(convo)
	return j > 0 && estimate(convo[:j]) >= c.room/10
}

// 计算下次请求预计占用的 token 数：优先采用上一次模型调用由提供商统计的输入 token 加上之后新增消息的估算值。
// 若尚无统计记录则按字符估算；但刚完成压缩后返回 -1 表示未知，需等下次实际调用测出准确值，避免连续无效压缩。
func (c *compactor) promptSize(system string, specs []ToolSpec, convo []Message) int {
	for i, m := range slices.Backward(convo) {

		if m.Role != RoleAssistant || m.Usage == nil || m.Seq <= c.seq {
			continue
		}
		u := m.Usage
		if prompt := u.Input + u.CacheRead + u.CacheWrite; prompt > 0 {
			return prompt + u.Output + estimate(convo[i+1:])
		}
	}
	if c.seq > 0 {
		return -1
	}
	raw, _ := json.Marshal(specs)
	return utf8.RuneCount(raw)/2 + utf8.RuneCountInString(system)/2 + estimate(convo)
}

// 粗略估算 token 数：按每 2 个字符约 1 个 token 计算，对英文和代码而言偏保守（略高于实际值），更安全。
func estimate(msgs []Message) int {
	n := 0
	for _, m := range msgs {
		for _, b := range m.Content {
			switch b.Type {
			case "text":
				n += utf8.RuneCountInString(b.Text) / 2
			case "thinking":
				n += utf8.RuneCountInString(b.Thinking) / 2
			case "toolCall", BlockServerToolCall:
				raw, _ := json.Marshal(b.Arguments)
				n += (utf8.RuneCount(raw) + len(b.Name)) / 2
			case BlockServerToolResult:
				n += len(b.Raw) / 2
			case "image":
				if b.Data != "" {
					n += imageTokens
				}
			}
		}
		n += 4
	}
	return n
}

func (c *compactor) summary(ctx context.Context, convo []Message) (Message, []Message, error) {
	j := c.tailStart(convo)
	if j <= 0 {
		return Message{}, nil, errNothingToCompact
	}
	tail := append([]Message{}, convo[j:]...)
	var earlier string
	if tail[0].Compacted != 0 {
		// 若不提取，前一次的摘要会随保留消息一起被剥离而丢失；这里把它抽出来一并交给模型重新归纳，并从第一条保留消息中移除旧摘要块。
		earlier = summaryOf(tail[0].Content[0].Text)
		tail[0].Content = tail[0].Content[1:]
		tail[0].Compacted = 0
		if len(tail[0].Content) == 0 {
			tail = tail[1:]
		}
	}
	text := transcriptWithin(convo[:j], earlier, c.room)
	am := c.model.Stream(ctx, Request{System: compactSystem, Messages: []Message{UserMessage(text + "\n\n" + compactAsk)}}, func(Delta) {})
	summary := strings.TrimSpace(am.Text())
	switch {
	case am.StopReason == StopError:
		return Message{}, nil, fmt.Errorf("整理上下文失败：%s", am.ErrorMessage)
	case am.StopReason == StopAborted || ctx.Err() != nil:
		return Message{}, nil, context.Canceled
	case summary == "":
		return Message{}, nil, errors.New("整理上下文失败：模型没有写出摘要")
	}
	marker := Message{
		Role: RoleCompaction, Content: Content{{Type: "text", Text: summary}}, API: am.API, Provider: am.Provider,
		Model: am.Model, Usage: am.Usage, Timestamp: now(),
	}
	if len(tail) > 0 {
		marker.KeepFrom = tail[0].Seq
	}
	return marker, tail, nil
}

func (c *compactor) tailStart(convo []Message) int {
	var starts []int
	for i, m := range convo {
		if m.Role == RoleUser || m.Role == RoleAssistant {
			starts = append(starts, i)
		}
	}
	limit := int(keepShare * float64(c.room))
	for rounds := keepRounds; rounds >= 1; rounds-- {
		if rounds > len(starts) {
			continue
		}
		j := starts[len(starts)-rounds]
		if j > 0 && (rounds == 1 || estimate(convo[j:]) <= limit) {
			return j
		}
	}
	return 0
}

// 将压缩摘要拼在保留消息之前。部分模型提供商不允许两条 user 消息连续出现，因此若第一条保留消息本身是 user，则把摘要合并进该消息开头。
func withSummary(marker Message, tail []Message) []Message {
	block := Block{Type: "text", Text: summaryIntro + marker.Text() + "\n</summary>"}
	out := make([]Message, 0, len(tail)+1)
	if len(tail) > 0 && tail[0].Role == RoleUser {
		first := tail[0]
		first.Content = append(Content{block}, first.Content...)
		first.Compacted = marker.Seq
		return append(append(out, first), tail[1:]...)
	}
	out = append(out, Message{Role: RoleUser, Content: Content{block}, Timestamp: marker.Timestamp, Seq: marker.Seq, Compacted: marker.Seq})
	return append(out, tail...)
}

func summaryOf(block string) string {
	return strings.TrimSuffix(strings.TrimPrefix(block, summaryIntro), "\n</summary>")
}

// 将对话历史整理成纯文本记录以供生成摘要，并逐步收紧长工具输出的截断长度，直至总字数控制在约一半可用空间内。
// 使用纯文本而非原始结构化消息，可以省去工具定义体积，也不会破坏 toolCall/toolResult 的配对约束。
func transcriptWithin(msgs []Message, earlier string, room int) string {
	budget := room // 字符数上限，按约 2 字符/token 折算大约占可用空间的一半
	var text string
	for _, clip := range []int{2000, 500, 200} {
		text = transcript(msgs, earlier, clip)
		if utf8.RuneCountInString(text) <= budget {
			return text
		}
	}
	rs := []rune(text)
	head := budget * 3 / 10
	return string(rs[:head]) + "\n\n……（中间的记录太长，已省略）……\n\n" + string(rs[len(rs)-(budget-head):])
}

func transcript(msgs []Message, earlier string, clip int) string {
	var b strings.Builder
	if earlier != "" {
		b.WriteString("【之前的摘要】\n" + earlier + "\n\n")
	}
	for _, m := range msgs {
		content := m.Content
		if m.Compacted != 0 && len(content) > 0 {
			b.WriteString("【之前的摘要】\n" + summaryOf(content[0].Text) + "\n\n")
			content = content[1:]
		}
		images := 0
		var text strings.Builder
		for _, c := range content {
			switch c.Type {
			case "text":
				text.WriteString(c.Text)
			case "image":
				images++
			case "toolCall", BlockServerToolCall:
				raw, _ := json.Marshal(c.Arguments)
				fmt.Fprintf(&text, "\n【调用工具 %s】%s", c.Name, clipRunes(string(raw), 500))
			case BlockServerToolResult:
				fmt.Fprintf(&text, "\n【%s 的结果】%s", c.Name, clipRunes(c.Text, clip))
			}
		}
		body := strings.TrimSpace(text.String())
		if images > 0 {
			body += fmt.Sprintf("（附 %d 张图片）", images)
		}
		switch m.Role {
		case RoleUser:
			b.WriteString("【员工】" + body)
		case RoleAssistant:
			if body == "" {
				continue
			}
			b.WriteString("【助手】" + body)
		case RoleToolResult:
			status := ""
			if m.IsError {
				status = "（出错）"
			}
			fmt.Fprintf(&b, "【%s 的结果%s】%s", m.ToolName, status, clipRunes(body, clip))
		default:
			continue
		}
		b.WriteString("\n\n")
	}
	return b.String()
}

func clipRunes(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	half := n / 2
	return string(rs[:half]) + fmt.Sprintf("……（省略 %d 字）……", len(rs)-n) + string(rs[len(rs)-half:])
}

// 当对话中图片数量或总字节数超限时，保留最新几张，其余图片所在的消息全部清理：返回清理后的副本与新水位线（最后一条被清理消息的 Seq + 1）。
// 未超限时返回原切片与 0。按整条消息清理，才能让下次运行仅凭水位线还原出与本次完全一致的内容。
func trimImages(convo []Message) ([]Message, int) {
	type at struct{ m, b int }
	var all []at
	size := 0
	for i, m := range convo {
		for k, b := range m.Content {
			if b.Type == "image" && b.Data != "" {
				all = append(all, at{i, k})
				size += len(b.Data)
			}
		}
	}
	if len(all) <= imageLimit && size <= imageBytesLimit {
		return convo, 0
	}
	// 保留最新的 imageKeep 张图片，且其总字节数不超过字节上限的一半。
	keep, kept := 0, 0
	for i := len(all) - 1; i >= 0 && keep < imageKeep; i-- {
		n := len(convo[all[i].m].Content[all[i].b].Data)
		if kept+n > imageBytesLimit/2 && keep > 0 {
			break
		}
		keep++
		kept += n
	}
	if keep >= len(all) {
		return convo, 0
	}
	before := convo[all[len(all)-keep-1].m].Seq + 1
	return dropImagesBefore(convo, before), before
}

// 返回副本，其中 Seq 小于 before 的消息里的图片替换为占位文本；不修改传入的消息。
func dropImagesBefore(convo []Message, before int) []Message {
	out := append([]Message{}, convo...)
	for i, m := range out {
		if m.Seq >= before || len(m.Images()) == 0 {
			continue
		}
		content := make(Content, len(m.Content))
		for k, b := range m.Content {
			if b.Type == "image" {
				b = Block{Type: "text", Text: imageDropped}
			}
			content[k] = b
		}
		out[i].Content = content
	}
	return out
}
