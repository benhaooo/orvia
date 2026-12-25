package signin

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

func TestMergeBotMadeMember(t *testing.T) {
	_, pool := testService(t)
	ctx := context.Background()
	q := query.New(pool)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	email, hash := "merge-to@example.com", crypto.HashPassword("password-x")
	to, err := q.CreateAccount(ctx, query.CreateAccountParams{Name: "网页成员", Role: "member", Email: &email, PasswordHash: &hash})
	must(err)
	var from, agent, conv string
	must(pool.QueryRow(ctx, `insert into users (name, role) values ('飞书来的', 'member') returning id`).Scan(&from))
	must(pool.QueryRow(ctx, `insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id`).Scan(&agent))
	must(pool.QueryRow(ctx, `insert into conversations (agent_id, kind, user_id) values ($1, 'feishu_p2p', $2) returning id`, agent, from).Scan(&conv))
	// 目标成员留有旧应用下的账号行。
	_, err = pool.Exec(ctx, `insert into feishu_accounts values ($1, 'cli_new', 'ou_from', 'on_from'), ($2, 'cli_old', 'ou_to', 'on_to')`, from, to)
	must(err)
	for _, u := range []string{from, to} {
		_, err = pool.Exec(ctx, `insert into feishu_tokens (user_id, access_token, expires_at) values ($1, $2, now())`, u, "token-of-"+u)
		must(err)
	}

	if bot, err := q.IsBotMadeMember(ctx, from); err != nil || !bot {
		t.Fatalf("a member with only a Feishu account is bot-made: %v %v", bot, err)
	}
	if bot, _ := q.IsBotMadeMember(ctx, to); bot {
		t.Fatal("a member with a password is not bot-made")
	}

	tx, err := pool.Begin(ctx)
	must(err)
	must(MergeMember(ctx, query.New(tx), from, to))
	must(tx.Commit(ctx))

	var owner, account, token string
	must(pool.QueryRow(ctx, `select user_id from conversations where id = $1`, conv).Scan(&owner))
	must(pool.QueryRow(ctx, `select open_id from feishu_accounts where user_id = $1`, to).Scan(&account))
	must(pool.QueryRow(ctx, `select access_token from feishu_tokens where user_id = $1`, to).Scan(&token))
	if owner != to || account != "ou_from" || token != "token-of-"+from {
		t.Fatalf("after merge: conversation %s, account %s, token %s", owner, account, token)
	}
	var left int
	must(pool.QueryRow(ctx, `select count(*) from users where id = $1`, from).Scan(&left))
	if left != 0 {
		t.Fatal("the merged member is still there")
	}
}

// 引用 users 的每个字段都要跟着迁移。新表没有在这里造数据，或 MergeMember 漏了它，都会失败。
func TestMergeMovesEveryReference(t *testing.T) {
	_, pool := testService(t)
	ctx := t.Context()
	one := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	from, to := one(`insert into users (name) values ('源') returning id`), one(`insert into users (name) values ('目标') returning id`)
	agent := one(`insert into agents (name, system_prompt, persona) values ('a', '', '{}') returning id`)
	conv := one(`insert into conversations (agent_id, kind, user_id) values ($1, 'web', $2) returning id`, agent, from)
	connector := one(`insert into connectors (slug, name, url, checked_by) values ('c', 'c', '', $1) returning id`, from)
	ids := strings.NewReplacer("$from", "'"+from+"'", "$conv", "'"+conv+"'", "$agent", "'"+agent+"'", "$connector", "'"+connector+"'")
	for _, sql := range []string{
		`insert into runs (conversation_id, agent_id, user_id, status) values ($conv, $agent, $from, 'succeeded')`,
		`insert into user_messages (conversation_id, user_id, user_name, text, via) values ($conv, $from, '源', '你好', 'web')`,
		`insert into messages (conversation_id, seq, role, user_id, data) values ($conv, 1, 'user', $from, '{}')`,
		`insert into audit_logs (user_id, agent_id, tool, label, summary) values ($from, $agent, 't', '', '')`,
		`insert into pending_actions (user_id, kind, payload) values ($from, 'k', '{}')`,
		`insert into feishu_accounts values ($from, 'cli', 'ou', 'on')`,
		`insert into feishu_tokens (user_id, access_token, expires_at) values ($from, 't', now())`,
		`insert into oidc_accounts values ($from, 'https://id.example.com', 's')`,
		`insert into web_sessions (user_id, token_hash, expires_at) values ($from, 'h', now())`,
		`insert into scheduled_tasks (user_id, agent_id, name, prompt, cron, deliver_to, conversation_id, next_run_at) values ($from, $agent, 'n', 'p', '0 9 * * *', 'web', $conv, now())`,
		`insert into connector_tokens (connector_id, user_id, access_token) values ($connector, $from, 't')`,
		`insert into files (conversation_id, user_id, source, path, version, name, mime_type, size, sha256, content) values ($conv, $from, 'input', 'p', 1, 'n', 'm', 1, 'x', 'x')`,
		`insert into skills (name, description, source, archive, size, files, created_by) values ('s', '', 'upload', 'x', 1, 1, $from)`,
	} {
		if _, err := pool.Exec(ctx, ids.Replace(sql)); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	rows, err := pool.Query(ctx, `select c.conrelid::regclass::text, a.attname::text from pg_constraint c
 join pg_attribute a on a.attrelid = c.conrelid and a.attnum = any(c.conkey)
 where c.contype = 'f' and c.confrelid = 'users'::regclass`)
	if err != nil {
		t.Fatal(err)
	}
	type column struct{ table, name string }
	columns, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c column, err error) { return c, r.Scan(&c.table, &c.name) })
	if err != nil || len(columns) == 0 {
		t.Fatalf("columns %v, %v", columns, err)
	}
	count := func(c column, userID string) string {
		t.Helper()
		return one(`select count(*)::text from `+c.table+` where `+c.name+` = $1`, userID)
	}
	for _, c := range columns {
		if count(c, from) != "1" {
			t.Errorf("%s.%s refers to users: add a row for it above", c.table, c.name)
		}
	}
	if err := db.Tx(ctx, pool, func(tx pgx.Tx) error { return MergeMember(ctx, query.New(tx), from, to) }); err != nil {
		t.Fatal(err)
	}
	for _, c := range columns {
		want := "1"
		if c.table == "web_sessions" {
			want = "0" // 源成员的登录会话直接删除，不迁移
		}
		if got := count(c, to); got != want {
			t.Errorf("%s.%s: %s rows moved to the merged member, want %s", c.table, c.name, got, want)
		}
	}
}
