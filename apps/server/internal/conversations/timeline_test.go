package conversations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/notify"
	"orvia/internal/runs"
)

type timelineFixture struct {
	t                         *testing.T
	pool                      *db.Pool
	tenant, agent, user, conv string
}

func fixture(t *testing.T) *timelineFixture {
	t.Helper()
	f := &timelineFixture{t: t, pool: dbtest.Pool(t)}
	f.tenant = f.id("insert into tenants(slug,name) values('test','企业') returning id")
	f.user = f.id("insert into users(tenant_id,name) values($1,'小王') returning id", f.tenant)
	f.agent = f.id("insert into agents(tenant_id,name,system_prompt,persona) values($1,'智能体','','{}') returning id", f.tenant)
	f.conv = f.id("insert into conversations(tenant_id,agent_id,user_id,kind) values($1,$2,$3,'feishu_p2p') returning id", f.tenant, f.agent, f.user)
	return f
}

func (f *timelineFixture) id(sql string, args ...any) string {
	f.t.Helper()
	var id string
	if err := f.pool.QueryRow(f.t.Context(), sql, args...).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *timelineFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *timelineFixture) run(prompt string, status runs.Status, src string) string {
	f.t.Helper()
	return f.id(`insert into runs(tenant_id,conversation_id,agent_id,user_id,prompt,status,source) values($1,$2,$3,$4,$5,$6,$7) returning id`, f.tenant, f.conv, f.agent, f.user, prompt, status, src)
}

func (f *timelineFixture) message(id string, seq int, role, data string) {
	f.t.Helper()
	f.exec(`insert into messages(tenant_id,conversation_id,run_id,seq,role,data) values($1,$2,$3,$4,$5,$6)`, f.tenant, f.conv, id, seq, role, data)
}

func (f *timelineFixture) page(limit int, before *string) TimelineSnapshot {
	f.t.Helper()
	s, err := New(f.pool, nil).Timeline(f.t.Context(), f.tenant, f.conv, limit, before)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func TestTimelineProjectsFactsAndPages(t *testing.T) {
	f := fixture(t)
	const feishu = `{"type":"feishu","userName":"小王"}`
	first := f.run("你好", runs.StatusSucceeded, feishu)
	f.message(first, 1, "user", `{"content":[{"type":"text","text":"internal prompt"}]}`)
	f.message(first, 2, "assistant", `{"content":[{"type":"text","text":"你好！"}]}`)
	lead := f.run("附件占位", runs.StatusSucceeded, `{"type":"feishu","via":"web","displayText":"","userName":"小李","files":[{"id":"file","name":"memo.pdf","size":9}]}`)
	for i, prompt := range []string{"一开始", "中途补充"} {
		id := f.run(prompt, runs.StatusMerged, feishu)
		f.exec("update runs set merged_into=$1, merged_after_seq=$2 where id=$3", lead, i*5, id)
	}
	f.message(lead, 3, "user", `{"content":[{"type":"text","text":"model input"}]}`)
	f.message(lead, 4, "assistant", `{"content":[{"type":"text","text":"检查"},{"type":"toolCall","id":"call","name":"removed_connector","arguments":{"q":"文档"},"meta":{"label":"旧名字","kind":"search","summary":"文档"}}]}`)
	data, _ := json.Marshal(map[string]any{"toolCallId": "call", "durationMs": 42, "content": []map[string]string{{"type": "text", "text": strings.Repeat("字", 4100)}}})
	f.message(lead, 5, "toolResult", string(data))
	f.message(lead, 6, "user", `{"content":[{"type":"text","text":"internal merged input"}]}`)
	f.message(lead, 7, "compaction", `{"toolCallId":"compact-1","durationMs":80,"content":[{"type":"text","text":"hidden summary"}]}`)
	f.message(lead, 8, "assistant", `{"content":[{"type":"text","text":"完成"}]}`)
	f.exec(`insert into pending_actions(tenant_id,run_id,user_id,kind,payload,status,tool_call_id,detail) values($1,$2,$3,'send','{"shown":{"title":"发送","body":"内容"}}','done','call','已发送')`, f.tenant, lead, f.user)
	f.exec(`insert into files(tenant_id,conversation_id,run_id,source,path,version,name,mime_type,size,sha256,delivered,content) values($1,$2,$3,'output','outputs/m.pdf',1,'m.pdf','application/pdf',1,'x',true,'x')`, f.tenant, f.conv, lead)
	f.run("停止", runs.StatusAborted, feishu)
	failed := f.run("失败", runs.StatusFailed, feishu)
	f.exec("update runs set error='internal secret', user_error='模型忙，请再试一次。' where id=$1", failed)
	unsupported := f.run("表情", runs.StatusFailed, feishu)
	f.exec("update runs set error='unsupported message' where id=$1", unsupported)
	all := f.page(100, nil)
	if all.LiveCursor != 0 || all.HasMore {
		t.Fatal(all)
	}
	var got []string
	for _, it := range all.Items {
		switch x := it.(type) {
		case userItem:
			got = append(got, x.Via+":"+x.Text)
			if x.RunID == lead && (x.Name != "小李" || len(x.Files) != 1 || x.Files[0].Size != 9) {
				t.Fatal(x)
			}
		case *assistantItem:
			got = append(got, x.Text)
		case *toolItem:
			got = append(got, x.Label)
			if !x.Done || !x.OK {
				t.Fatal(x)
			}
			if x.ID == "call" && (x.MS != 42 || len([]rune(x.Output)) != 4000 || x.Summary != "文档" || x.ToolKind != "search") {
				t.Fatal(x)
			}
		case confirmItem:
			got = append(got, x.Title+x.Detail)
		case filesItem:
			got = append(got, string(x.Files[0].Preview))
		case noticeItem:
			got = append(got, x.Text)
		}
	}
	want := []string{"feishu:你好", "你好！", "web:", "feishu:一开始", "检查", "旧名字", "发送已发送", "feishu:中途补充", "整理上下文", "完成", "pdf", "feishu:停止", "已停止", "feishu:失败", "模型忙，请再试一次。", "feishu:表情"}
	if !slices.Equal(got, want) {
		t.Fatalf("items = %v", got)
	}
	var items []TimelineItem
	var before *string
	for i := range 5 {
		page := f.page(1, before)
		items = slices.Concat(page.Items, items)
		if page.HasMore != (i < 4) || (page.NextBefore != nil) != page.HasMore {
			t.Fatalf("page %d: %+v", i, page)
		}
		before = page.NextBefore
	}
	if !reflect.DeepEqual(items, all.Items) {
		t.Fatal("pages differ from full projection")
	}
}

func TestTimelineLiveTail(t *testing.T) {
	f := fixture(t)
	id := f.run("查看", runs.StatusRunning, `{"type":"web"}`)
	f.message(id, 1, "assistant", `{"content":[{"type":"text","text":"已保存"},{"type":"toolCall","id":"t","name":"test"}]}`)
	emit := func(typ, data string) {
		f.exec("insert into live_events(tenant_id,conversation_id,run_id,type,data) values($1,$2,$3,$4,$5)", f.tenant, f.conv, id, typ, data)
	}
	emit("text", `{"seq":1,"delta":"已保存"}`)
	emit("tool_start", `{"id":"t","name":"test"}`)
	emit("tool_start", `{"seq":2,"id":"tail","name":"compact","label":"整理上下文"}`)
	emit("outputs", `{"files":[{"name":"a"}]}`)
	emit("outputs", `{"files":[{"name":"b"}]}`)
	emit("text", `{"seq":2,"delta":"新"}`)
	emit("text", `{"seq":2,"delta":"内容"}`)
	snap := f.page(20, nil)
	if len(snap.Items) != 5 || snap.Items[4].(*assistantItem).Text != "新内容" || snap.LiveOutputsByRun[id][0].Name != "b" || !slices.Equal(snap.Open, []string{id}) || snap.LiveCursor != 7 {
		t.Fatalf("%+v", snap)
	}
	f.message(id, 2, "assistant", `{"content":[{"type":"text","text":"新内容"}]}`)
	snap = f.page(20, nil)
	texts := []string{}
	for _, item := range snap.Items {
		if x, ok := item.(*assistantItem); ok {
			texts = append(texts, x.Text)
		}
	}
	if !slices.Equal(texts, []string{"已保存", "新内容"}) {
		t.Fatal(texts)
	}
}

func TestTimelineAccessAndStreamResync(t *testing.T) {
	f := fixture(t)
	a := access.New(f.pool, nil)
	h := Handlers{Access: a, Sessions: auth.New(f.pool, ""), Conversations: New(f.pool, a), Hub: notify.New(f.pool)}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go h.Hub.Run(ctx)
	mux := http.NewServeMux()
	h.Register(mux)
	request := func(user, path string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		if err := h.Sessions.Create(ctx, res, user, f.tenant); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, "GET", "/api/conversations/"+f.conv+path, nil)
		req.AddCookie(res.Result().Cookies()[0])
		res = httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	other := f.id("insert into users(tenant_id,name) values($1,'另一成员') returning id", f.tenant)
	if res := request(other, "/timeline"); res.Code != 404 {
		t.Fatal(res.Code)
	}
	if res := request(f.user, "/timeline?limit=101"); res.Code != 400 {
		t.Fatal(res.Code)
	}
	if res := request(f.user, "/stream?after=99"); res.Code != 200 || !strings.Contains(res.Body.String(), "event: resync") {
		t.Fatal(res.Body.String())
	}
	if res := request(f.user, "/timeline"); res.Code != 200 || !strings.Contains(res.Body.String(), `"items":[]`) {
		t.Fatal(res.Body.String())
	}
}
