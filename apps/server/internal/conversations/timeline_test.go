package conversations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/chat"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/dbtest"
	"orvia/internal/platform/notify"
	"orvia/internal/runs"
	"orvia/internal/timeline"
)

type timelineFixture struct {
	t                 *testing.T
	pool              *db.Pool
	agent, user, conv string
}

func fixture(t *testing.T) *timelineFixture {
	t.Helper()
	f := &timelineFixture{t: t, pool: dbtest.Pool(t)}
	f.user = f.id("insert into users(name) values('小王') returning id")
	f.agent = f.id("insert into agents(name,system_prompt,persona) values('智能体','','{}') returning id")
	f.conv = f.id("insert into conversations(agent_id,user_id,kind) values($1,$2,'feishu_p2p') returning id", f.agent, f.user)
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

// run 存一个 run，和开始时交给它的一条消息。
func (f *timelineFixture) run(text string, status chat.RunStatus) string {
	f.t.Helper()
	id := f.id(`insert into runs(conversation_id,agent_id,user_id,status) values($1,$2,$3,$4) returning id`, f.conv, f.agent, f.user, status)
	f.exec(`update user_messages set status='accepted', run_id=$2, after_seq=(select coalesce(max(seq),0) from messages) where id=$1`, f.say(text, chat.MessagePending), id)
	return id
}

// say 存一条没有 run 处理的消息。
func (f *timelineFixture) say(text string, status chat.MessageStatus) string {
	f.t.Helper()
	return f.id(`insert into user_messages(conversation_id,user_id,user_name,text,via,status) values($1,$2,'小王',$3,'feishu',$4) returning id`, f.conv, f.user, text, status)
}

func (f *timelineFixture) message(id string, seq int, role, data string) {
	f.t.Helper()
	f.exec(`insert into messages(conversation_id,run_id,seq,role,data) values($1,$2,$3,$4,$5)`, f.conv, id, seq, role, data)
}

func (f *timelineFixture) page(limit int, before *string) Snapshot {
	f.t.Helper()
	s, err := New(f.pool, nil).Timeline(f.t.Context(), f.conv, limit, before)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func TestTimelineProjectsFactsAndPages(t *testing.T) {
	f := fixture(t)
	f.say("最早就取消了", chat.MessageCancelled)
	first := f.run("你好", chat.RunSucceeded)
	f.message(first, 1, "user", `{"content":[{"type":"text","text":"internal prompt"}]}`)
	f.message(first, 2, "assistant", `{"content":[{"type":"text","text":"你好！"}]}`)
	lead := f.run("", chat.RunSucceeded)
	f.exec(`update user_messages set user_name='小李', via='web', attachments='[{"fileId":"file","name":"memo.pdf","size":9},{"name":"图片","feishu":{"kind":"image","key":"secret","messageId":"om"}}]' where run_id=$1`, lead)
	for i, text := range []string{"一起处理", "中途补充"} {
		f.exec("update user_messages set status='accepted', run_id=$2, after_seq=$3 where id=$1", f.say(text, chat.MessagePending), lead, 2+i*4)
	}
	f.message(lead, 3, "user", `{"content":[{"type":"text","text":"model input"}]}`)
	f.message(lead, 4, "assistant", `{"content":[{"type":"text","text":"检查"},{"type":"toolCall","id":"call","name":"removed_connector","arguments":{"q":"文档"},"meta":{"label":"旧名字","kind":"search","summary":"文档"}}]}`)
	data, _ := json.Marshal(map[string]any{"toolCallId": "call", "durationMs": 42, "content": []map[string]string{{"type": "text", "text": strings.Repeat("字", 4100)}}})
	f.message(lead, 5, "toolResult", string(data))
	f.message(lead, 6, "user", `{"content":[{"type":"text","text":"internal merged input"}]}`)
	f.message(lead, 7, "compaction", `{"toolCallId":"compact-1","durationMs":80,"content":[{"type":"text","text":"hidden summary"}]}`)
	f.message(lead, 8, "assistant", `{"content":[{"type":"text","text":"完成"}]}`)
	f.exec(`insert into confirmations(run_id,after_call_id,items,status) values($1,'call','[{"callId":"call","title":"发送","body":"内容","status":"done","detail":"已发送"}]','done')`, lead)
	f.exec(`insert into files(conversation_id,run_id,source,path,version,name,mime_type,size,sha256,delivered,content) values($1,$2,'output','outputs/m.pdf',1,'m.pdf','application/pdf',1,'x',true,'x')`, f.conv, lead)
	stopped := f.run("停止", chat.RunAborted)
	f.exec("update runs set finished_at=now() where id=$1", stopped)
	f.say("没开始就取消了", chat.MessageCancelled)
	failed := f.run("失败", chat.RunFailed)
	f.exec("update runs set error='internal secret', user_error='模型忙，请再试一次。', finished_at=now() where id=$1", failed)
	f.say("表情", chat.MessageUnsupported)
	f.say("排队", chat.MessagePending)
	all := f.page(100, nil)
	if all.Cursor != 0 || all.HasMore || len(all.Runs) != 4 || all.Runs[stopped].End == nil {
		t.Fatal(all)
	}
	want := []string{
		"员工：最早就取消了cancelled", "员工：你好", "回复：你好！",
		"员工：", "员工：一起处理", "回复：检查", "工具：旧名字文档", "确认：done 发送done已发送", "员工：中途补充", "工具：整理上下文", "回复：完成", "成品：m.pdf",
		"员工：停止", "提示：已停止", "员工：没开始就取消了cancelled", "员工：失败", "提示：模型忙，请再试一次。", "员工：排队waiting",
	}
	if got := outline(all.Items); !slices.Equal(got, want) {
		t.Fatalf("items = %q", got)
	}
	user := all.Items[3].(*timeline.User)
	if user.Name != "小李" || user.Via != chat.ViaWeb || *user.RunID != lead {
		t.Fatal(user)
	}
	// 还没下载的附件只有名字，飞书的下载位置不发给网页。
	if raw, _ := json.Marshal(user.Files); string(raw) != `[{"fileId":"file","name":"memo.pdf","size":9},{"name":"图片"}]` {
		t.Fatalf("files = %s", raw)
	}
	if later := all.Items[8].(*timeline.User); *later.RunID != lead {
		t.Fatal(later)
	}
	if waiting := all.Items[len(all.Items)-1].(*timeline.User); waiting.RunID != nil {
		t.Fatal(waiting)
	}
	if x := all.Items[6].(*timeline.Tool); x.MS != 42 || len([]rune(x.Output)) != 4000 || x.ToolKind != "search" {
		t.Fatal(x)
	}
	if x := all.Items[7].(*timeline.Confirm); len(x.Items) != 1 || x.Items[0].Title != "发送" || x.Items[0].Detail != "已发送" {
		t.Fatal(x)
	}
	for size := 1; size <= 4; size++ {
		f.samePages(size, all.Items)
	}
}

// samePages 每页取 size 个 run，一直翻到最早，拼起来要和 all 一样：不重复，也不遗漏。
func (f *timelineFixture) samePages(size int, all []timeline.Item) {
	f.t.Helper()
	var items []timeline.Item
	var before *string
	for more := true; more; {
		page := f.page(size, before)
		if (page.NextBefore != nil) != page.HasMore || len(page.Runs) > size || (page.HasMore && len(page.Runs) != size) {
			f.t.Fatalf("page of %d: %+v", size, page)
		}
		items = slices.Concat(page.Items, items)
		before, more = page.NextBefore, page.HasMore
	}
	if !reflect.DeepEqual(items, all) {
		f.t.Fatalf("pages of %d: %q, want %q", size, outline(items), outline(all))
	}
}

func TestTimelineOfMessagesWithoutRuns(t *testing.T) {
	f := fixture(t)
	f.say("表情", chat.MessageUnsupported)
	if got := f.page(20, nil); len(got.Items) != 0 || got.HasMore {
		t.Fatalf("%+v", got)
	}
	f.say("取消了", chat.MessageCancelled)
	f.say("在等", chat.MessagePending)
	if got := f.page(20, nil); !slices.Equal(outline(got.Items), []string{"员工：取消了cancelled", "员工：在等waiting"}) || got.HasMore {
		t.Fatalf("%q", outline(got.Items))
	}
}

// 没有 run 处理的消息正好和 run 同一时刻，或者好几条挤在两页之间，都只出现在一页里。
func TestPagesSplitMessagesWithoutRuns(t *testing.T) {
	f := fixture(t)
	at := func(table, id string, second int) {
		column := map[string]string{"runs": "started_at", "user_messages": "created_at"}[table]
		f.exec("update "+table+" set "+column+"=timestamptz '2026-12-26 09:00:00+08' + make_interval(secs => $2) where id=$1", id, second)
	}
	for i, text := range []string{"一", "二", "三"} {
		at("runs", f.run(text, chat.RunSucceeded), 10*(i+1))
	}
	for _, second := range []int{1, 2, 10, 15, 20, 21, 29, 30, 40} {
		at("user_messages", f.say(strconv.Itoa(second), chat.MessageCancelled), second)
	}
	all := f.page(100, nil)
	var got []string
	for _, it := range all.Items {
		got = append(got, it.(*timeline.User).Text)
	}
	if strings.Join(got, " ") != "1 2 一 10 15 二 20 21 29 三 30 40" {
		t.Fatal(got)
	}
	for size := 1; size <= 3; size++ {
		f.samePages(size, all.Items)
	}
}

// 回归：时间线查询只取 text 和 toolCall 块，模型服务端做的联网搜索在网页上看不到。
func TestTimelineShowsServerSearch(t *testing.T) {
	f := fixture(t)
	r := f.run("查天气", chat.RunSucceeded)
	f.message(r, 1, "user", `{"content":[{"type":"text","text":"查天气"}]}`)
	f.message(r, 2, "assistant", `{"content":[`+
		`{"type":"serverToolCall","id":"srv","name":"web_search","arguments":{"query":"北京天气"},"meta":{"label":"联网搜索","kind":"read","summary":"北京天气"}},`+
		`{"type":"serverToolResult","id":"srv","name":"web_search","durationMs":1200,"text":"1. 北京天气 https://w.example","raw":{"type":"web_search_tool_result","content":[{"encrypted_content":"big"}]}},`+
		`{"type":"text","text":"晴"}]}`)
	items := f.page(100, nil).Items
	if got := outline(items); !slices.Equal(got, []string{"员工：查天气", "工具：联网搜索北京天气", "回复：晴"}) {
		t.Fatalf("items = %q", got)
	}
	if x := items[1].(*timeline.Tool); x.Output != "1. 北京天气 https://w.example" || x.MS != 1200 {
		t.Fatalf("search step = %+v", x)
	}
}

func TestConversationAccessAndStreamResync(t *testing.T) {
	f := fixture(t)
	a := access.New(f.pool, nil)
	hub := notify.New(f.pool)
	h := Handlers{Access: a, Sessions: auth.New(f.pool, ""), Conversations: New(f.pool, a), Hub: hub, Runs: runs.NewEnqueuer(f.pool, nil, hub, nil, a, "")}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	hubCtx, stopHub := context.WithCancel(ctx)
	defer stopHub()
	go h.Hub.Run(hubCtx)
	mux := http.NewServeMux()
	h.Register(mux)
	request := func(user, method, path string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		if err := h.Sessions.Create(ctx, res, user); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, method, "/api/conversations/"+f.conv+path, nil)
		req.AddCookie(res.Result().Cookies()[0])
		res = httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	other := f.id("insert into users(name) values('另一成员') returning id")
	if res := request(other, "GET", "/timeline"); res.Code != 404 {
		t.Fatal(res.Code)
	}
	if res := request(f.user, "GET", "/timeline?limit=101"); res.Code != 400 {
		t.Fatal(res.Code)
	}
	if res := request(f.user, "GET", "/stream?after=99"); res.Code != 200 || !strings.Contains(res.Body.String(), "event: resync") {
		t.Fatal(res.Body.String())
	}
	if res := request(f.user, "GET", "/timeline"); res.Code != 200 || !strings.Contains(res.Body.String(), `"items":[]`) {
		t.Fatal(res.Body.String())
	}
	waiting := f.say("排队", chat.MessagePending)
	for _, c := range []struct {
		user string
		code int
		want chat.MessageStatus
	}{{other, 404, chat.MessagePending}, {f.user, 200, chat.MessageCancelled}} {
		if res := request(c.user, "POST", "/stop"); res.Code != c.code || f.id("select status from user_messages where id=$1", waiting) != string(c.want) {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	// 服务停止时推送连接要立刻结束，否则 http.Server.Shutdown 会一直等它。
	stopHub()
	if res := request(f.user, "GET", "/stream"); res.Code != 200 || !strings.Contains(res.Body.String(), "event: ready") || ctx.Err() != nil {
		t.Fatal(res.Code, res.Body.String(), ctx.Err())
	}
}
