package connectors

import (
	"context"
	"os"
	"slices"
	"testing"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

// 回归：同一个事务里插入的工具 created_at 相同，以前它们之间的顺序没有保证。表小时 Postgres 走 key 上的索引，碰巧按名字排；
// 表大了改成顺序扫描，顺序就取决于行在磁盘上的位置，而同步时无条件 update 会挪动行。工具顺序一变，每个会话的缓存都会失效一次。
// 这里关掉索引扫描，模拟表大了之后的查询计划。需要通过 ORVIA_TEST_DATABASE_URL 指定一个空数据库。
func TestRunToolOrder(t *testing.T) {
	url := os.Getenv("ORVIA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ORVIA_TEST_DATABASE_URL to an empty database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var tenant, connector string
	must(pool.QueryRow(ctx, `insert into tenants (slug, name) values ('order-' || gen_random_uuid(), 't') returning id`).Scan(&tenant))
	must(pool.QueryRow(ctx, `insert into connectors (tenant_id, slug, name, url) values ($1, 'crm', 'CRM', 'http://crm.test') returning id`, tenant).Scan(&connector))
	tx, err := pool.Begin(ctx)
	must(err)
	for _, name := range []string{"a_tool", "b_tool", "c_tool"} {
		_, err = tx.Exec(ctx, `insert into connector_tools (connector_id, name, key, label, enabled) values ($1, $2, 'crm__' || $2, $2, true)`, connector, name)
		must(err)
	}
	must(tx.Commit(ctx))
	_, err = pool.Exec(ctx, `update connector_tools set updated_at = now() where connector_id = $1 and name = 'a_tool'`, connector)
	must(err)

	conn, err := pool.Acquire(ctx)
	must(err)
	defer conn.Release()
	_, err = conn.Exec(ctx, `set enable_indexscan = off; set enable_bitmapscan = off`)
	must(err)
	defer func() { _, _ = conn.Exec(ctx, `reset enable_indexscan; reset enable_bitmapscan`) }()
	keys := []string{"crm__a_tool", "crm__b_tool", "crm__c_tool"}
	rows, err := query.New(conn).RunConnectorTools(ctx, query.RunConnectorToolsParams{TenantID: tenant, Keys: keys})
	must(err)
	var got []string
	for _, r := range rows {
		got = append(got, r.Name)
	}
	if want := []string{"a_tool", "b_tool", "c_tool"}; !slices.Equal(got, want) {
		t.Fatalf("tool order = %v, want %v", got, want)
	}
}
