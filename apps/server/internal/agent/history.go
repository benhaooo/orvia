package agent

// LoadHistory turns a conversation's stored messages, in seq order, into what a run continues from. After a
// compaction that is its summary, the messages it kept and everything since; callers may load from the latest
// compaction's KeepFrom (or its own seq) on.
func LoadHistory(stored []Message) []Message {
	view := stored
	for i := len(stored) - 1; i >= 0; i-- {
		m := stored[i]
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

// PrepareHistory makes stored messages safe to send to a model again:
//   - start at a user message;
//   - drop failed assistant turns and tool calls that never got a result (a crash mid-tool), since providers
//     reject a tool call without its result.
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
