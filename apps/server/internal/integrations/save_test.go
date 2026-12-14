package integrations

import (
	"testing"

	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

// 接入飞书必须选回复的智能体，不再落到「第一个智能体」上；智能体在校验凭证前检查，不用连飞书。
func TestSaveNeedsAnAgent(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `insert into agents (name, system_prompt, persona) values ('a', 'p', '{}')`); err != nil {
		t.Fatal(err)
	}
	s := New(pool, nil, crypto.New("test"), nil, &config.Config{})
	for _, id := range []string{"", "not-a-uuid", "00000000-0000-0000-0000-000000000001"} {
		if _, err := s.Save(ctx, ConfigInput{AppID: "cli_test", AppSecret: "secret", AgentID: id}); err == nil {
			t.Errorf("saved Feishu with agent %q", id)
		}
	}
	if _, err := query.New(pool).FeishuChannel(ctx); err == nil {
		t.Fatal("a channel was created")
	}
}
