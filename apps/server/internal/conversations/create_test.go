package conversations

import (
	"testing"

	"orvia/internal/auth"
)

// 没有默认智能体：新建网页会话必须指明智能体，后端不替员工挑。
func TestCreateNeedsAnAgent(t *testing.T) {
	f := fixture(t)
	s := New(f.pool, nil)
	me := &auth.User{ID: f.user, Name: "小王"}
	for _, id := range []string{"", "not-a-uuid", "00000000-0000-0000-0000-000000000001"} {
		if _, err := s.Create(t.Context(), me, id); err == nil {
			t.Errorf("created a conversation with agent %q", id)
		}
	}
	v, err := s.Create(t.Context(), me, f.agent)
	if err != nil || v.AgentID != f.agent {
		t.Fatalf("create with an agent: %+v %v", v, err)
	}
}
