package agent

// PrepareHistory makes stored messages safe to send to a model again:
//   - keep at most max messages, starting at a user message;
//   - drop failed assistant turns and tool calls that never got a result (a crash mid-tool), since providers
//     reject a tool call without its result.
func PrepareHistory(messages []Message, max int) []Message {
	if max <= 0 {
		max = 80
	}
	start := len(messages) - max
	if start < 0 {
		start = 0
	}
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
