package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Long conversations are compacted: when a request would fill most of the room it may take, the model writes a
// summary of everything but the last few rounds, and the run goes on from the summary and those rounds. The room
// is the model's context window less its longest answer, and no more than the model's compaction limit: models
// use a long context less well than their window suggests, and every step resends all of it. The decision rests on the provider's own token
// counts; providers' "too long" errors have no common form, so a request is never sent hoping it fits.
// The summary is stored as a compaction message, so later runs continue from it too. Until the next compaction
// the start of every request stays the same, which keeps providers' prompt caches warm.
//
// Pictures are cleaned up on their own: when the conversation holds many, the older ones are taken out (their
// text, with the path, stays) and the stored messages are changed to match, so later runs send the same. That
// breaks the cache once, so it only happens past a limit, and then in one go.
const (
	// DefaultContextWindow is used when the model's window is neither configured nor known.
	DefaultContextWindow = 128_000
	// DefaultCompactLimit is the most a request may take before compacting when the model sets no limit.
	DefaultCompactLimit = 200_000
	// defaultOutput is the room kept for the answer when the longest one is not configured.
	defaultOutput = 8192
	// compactAt is the share of the room at which the conversation is compacted.
	compactAt = 0.8
	// keepRounds rounds (a prompt, or a model turn with its tool results) are kept after the summary, as long as
	// they take at most keepShare of the room; at least the last round is.
	keepRounds = 3
	keepShare  = 0.25

	imageLimit      = 20
	imageBytesLimit = 20 << 20
	imageKeep       = 6
	// imageTokens is a rough cost of one picture, for estimates.
	imageTokens = 1600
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

// compactor decides when to compact a run's conversation and does it.
type compactor struct {
	model Model
	// room is what a request may take: the window less the answer, at most the compaction limit.
	room int
	// seq is the latest compaction's: usage reported before it describes a context that is gone.
	seq int
}

// Room is what a request may take before compacting; zeros mean the defaults.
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

// due reports whether the next request would pass the compaction mark, with enough before the kept rounds to be
// worth summarizing: when the prompt and tools take most of the window, a summary would not make room.
func (c *compactor) due(system string, specs []ToolSpec, convo []Message) bool {
	n := c.promptSize(system, specs, convo)
	if n < 0 || float64(n) < compactAt*float64(c.room) {
		return false
	}
	j := c.tailStart(convo)
	return j > 0 && estimate(convo[:j]) >= c.room/10
}

// promptSize is how many tokens the next request takes: the last call's prompt as the provider counted it, plus
// what was added since. Without one it is estimated, except right after a compaction, where it is unknown (-1):
// the next call measures it, and compacting again before that could repeat for nothing.
func (c *compactor) promptSize(system string, specs []ToolSpec, convo []Message) int {
	for i := len(convo) - 1; i >= 0; i-- {
		m := convo[i]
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

// estimate is a rough token count: about two characters a token, more than real for English and code, which is
// the safe side.
func estimate(msgs []Message) int {
	n := 0
	for _, m := range msgs {
		for _, b := range m.Content {
			switch b.Type {
			case "text":
				n += utf8.RuneCountInString(b.Text) / 2
			case "thinking":
				n += utf8.RuneCountInString(b.Thinking) / 2
			case "toolCall":
				raw, _ := json.Marshal(b.Arguments)
				n += (utf8.RuneCount(raw) + len(b.Name)) / 2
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

// compact has the model summarize all but the last rounds of convo, records the summary (record numbers it), and
// returns what the run goes on with.
func (c *compactor) compact(ctx context.Context, convo []Message, record func(Message) Message) ([]Message, error) {
	j := c.tailStart(convo)
	if j <= 0 {
		return convo, errNothingToCompact
	}
	tail := append([]Message{}, convo[j:]...)
	var earlier string
	if tail[0].Compacted != 0 {
		// The previous summary would otherwise be lost: it goes to the model with the rest, and off the message.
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
		return convo, fmt.Errorf("整理上下文失败：%s", am.ErrorMessage)
	case am.StopReason == StopAborted || ctx.Err() != nil:
		return convo, context.Canceled
	case summary == "":
		return convo, errors.New("整理上下文失败：模型没有写出摘要")
	}
	marker := Message{Role: RoleCompaction, Content: Content{{Type: "text", Text: summary}}, API: am.API, Provider: am.Provider,
		Model: am.Model, Usage: am.Usage, Timestamp: now()}
	if len(tail) > 0 {
		marker.KeepFrom = tail[0].Seq
	}
	marker = record(marker)
	c.seq = marker.Seq
	return withSummary(marker, tail), nil
}

// tailStart is where the kept rounds begin: the last keepRounds rounds, fewer when they are too big.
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

// withSummary puts a compaction's summary in front of the messages it kept. Two user messages in a row are not
// accepted everywhere, so when the first kept message is the employee's, the summary goes into it.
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

// transcriptWithin writes msgs as plain text for the summary, cutting long tool output until it fits in about
// half the room. Plain text, rather than the messages themselves, needs no tool definitions and has no pairing
// rules to break.
func transcriptWithin(msgs []Message, earlier string, room int) string {
	budget := room // characters: about half the room in tokens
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
			case "toolCall":
				raw, _ := json.Marshal(c.Arguments)
				fmt.Fprintf(&text, "\n【调用工具 %s】%s", c.Name, clipRunes(string(raw), 500))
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

// trimImages takes all but the newest pictures out of convo once there are too many, or too much of them, and
// says which messages changed. It copies what it changes: the messages also belong to the run's record.
func trimImages(convo []Message) ([]Message, []int) {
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
		return convo, nil
	}
	// Keep the newest imageKeep, and no more than half the byte limit of them.
	keep, kept := 0, 0
	for i := len(all) - 1; i >= 0 && keep < imageKeep; i-- {
		n := len(convo[all[i].m].Content[all[i].b].Data)
		if kept+n > imageBytesLimit/2 && keep > 0 {
			break
		}
		keep++
		kept += n
	}
	out := append([]Message{}, convo...)
	var changed []int
	for _, p := range all[:len(all)-keep] {
		if len(changed) == 0 || changed[len(changed)-1] != p.m {
			out[p.m].Content = append(Content{}, out[p.m].Content...)
			changed = append(changed, p.m)
		}
		out[p.m].Content[p.b] = Block{Type: "text", Text: imageDropped}
	}
	return out, changed
}
