package agent

import "slices"

// 将按 seq 排序的已存储消息还原为可供本轮运行续接的上下文。若存在压缩记录，则只取最新一次压缩的摘要、它保留的消息以及之后的新消息；
// 调用方也可以直接从最新压缩的 KeepFrom（或该压缩本身的 seq）开始加载。
func LoadHistory(stored []Message) []Message {
	view := stored
	for i, m := range slices.Backward(stored) {

		if m.Role != RoleCompaction {
			continue
		}
		var tail []Message
		if m.KeepFrom > 0 {
			for _, s := range stored[:i] {
				if s.Seq >= m.KeepFrom && s.Role != RoleCompaction {
					tail = append(tail, s)
				}
			}
		}
		view = append(withSummary(m, tail), stored[i+1:]...)
		break
	}
	return PrepareHistory(view)
}

// 清洗已存储的消息使其可安全再次发给模型：
//   - 必须从一条 user 消息开始；
//   - 丢弃失败的 assistant 轮次，以及没有收到结果的 toolCall（工具执行中途崩溃所致），因为模型提供商不允许缺少结果的孤立工具调用。
func PrepareHistory(messages []Message) []Message {
	start := 0
	for start < len(messages) && messages[start].Role != RoleUser {
		start++
	}
	recent := messages[start:]

	answered := map[string]bool{}
	for _, m := range recent {
		if m.Role == RoleToolResult {
			answered[m.ToolCallID] = true
		}
	}
	dropped := map[string]bool{}
	out := make([]Message, 0, len(recent))
	for _, m := range recent {
		switch m.Role {
		case RoleAssistant:
			calls := m.ToolCalls()
			unanswered := false
			for _, c := range calls {
				if !answered[c.ID] {
					unanswered = true
				}
			}
			if m.StopReason == StopError || unanswered {
				for _, c := range calls {
					dropped[c.ID] = true
				}
				continue
			}
		case RoleToolResult:
			if dropped[m.ToolCallID] {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}
