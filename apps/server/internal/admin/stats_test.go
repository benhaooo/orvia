package admin

import (
	"encoding/json"
	"fmt"
	"testing"

	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/db/query"
)

// 概览、全景、审计和飞书接入页都按会话的入口统计 run。一起处理的几条消息只算一次，等待和看不懂的消息不算。
func TestStatsCountRunsByEntry(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := t.Context()
	one := func(sql string, args ...any) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	user := one(`insert into users (name) values ('甲') returning id`)
	agent := one(`insert into agents (name, system_prompt, persona) values ('a', 'p', '{}') returning id`)
	runs := map[string]int{"web": 1, "feishu_p2p": 2, "feishu_group": 3, "scheduled": 4}
	for kind, n := range runs {
		conv := one(`insert into conversations (agent_id, kind, user_id) values ($1, $2, $3) returning id`, agent, kind, user)
		for range n {
			run := one(`insert into runs (conversation_id, agent_id, user_id, status) values ($1, $2, $3, 'succeeded') returning id`, conv, agent, user)
			for range 2 {
				one(`insert into user_messages (conversation_id, user_id, user_name, text, via, status, run_id, after_seq) values ($1, $2, '甲', '问', 'web', 'accepted', $3, 0) returning id`, conv, user, run)
			}
			one(`insert into audit_logs (run_id, user_id, agent_id, tool, label, summary) values ($1, $2, $3, 't', '', '') returning id`, run, user, agent)
		}
		one(`insert into user_messages (conversation_id, user_id, user_name, text, via, status) values ($1, $2, '甲', '等着', 'web', 'pending') returning id`, conv, user)
		one(`insert into user_messages (conversation_id, user_id, user_name, text, via, status) values ($1, $2, '甲', '', 'feishu', 'unsupported') returning id`, conv, user)
	}

	q := query.New(pool)
	check := func(what string, raw json.RawMessage, err error) {
		t.Helper()
		var rows []struct {
			Entry string
			Runs  *int
		}
		if err == nil {
			err = json.Unmarshal(raw, &rows)
		}
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		got := map[string]int{}
		for _, r := range rows {
			if r.Runs == nil {
				got[r.Entry]++
			} else {
				got[r.Entry] += *r.Runs
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(runs) {
			t.Errorf("%s: %v, want %v", what, got, runs)
		}
	}
	byEntry, err := q.OverviewByEntry(ctx, 7)
	check("overview", byEntry, err)
	audit, err := q.AuditLog(ctx, query.AuditLogParams{RowLimit: 100})
	check("audit log", audit, err)
	replay, err := q.AtlasReplayRuns(ctx, 7)
	check("atlas replay", replay, err)
	flows, err := q.AtlasFlows(ctx, 7)
	raw, _ := json.Marshal(flows)
	check("atlas flows", raw, err)

	totals, err := q.OverviewTotals(ctx, 7)
	if err != nil || totals.Runs != 10 || totals.Users != 1 {
		t.Errorf("overview totals: %+v %v", totals, err)
	}
	st, err := q.FeishuStats(ctx)
	if err != nil || st.Runs7d != 5 || st.People7d != 1 {
		t.Errorf("Feishu stats: %+v %v", st, err)
	}
	raw, err = q.Members(ctx)
	var members []struct {
		Runs         int
		LastActiveAt *string
	}
	if err == nil {
		err = json.Unmarshal(raw, &members)
	}
	if err != nil || len(members) != 1 || members[0].Runs != 10 || members[0].LastActiveAt == nil {
		t.Errorf("members: %s %v", raw, err)
	}
}
