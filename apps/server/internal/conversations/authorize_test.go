package conversations

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"orvia/internal/auth"
	"orvia/internal/connectors"
	"orvia/internal/runs"
	"orvia/internal/timeline"
)

// oauthConnector 接入一个要员工本人授权的系统，它和 demo 一样有 look 工具。返回连接器 ID。
func (c *company) oauthConnector(slug, name string) string {
	c.t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"tok","token_type":"Bearer","expires_in":3600}`)
	}))
	c.t.Cleanup(srv.Close)
	oauth, _ := json.Marshal(map[string]any{"authorizationEndpoint": srv.URL + "/authorize", "tokenEndpoint": srv.URL + "/token", "clientId": "orvia", "manual": true})
	id := c.id("insert into connectors(slug,name,url,transport,auth,oauth) values($1,$2,$3,'streamable','user_oauth',$4) returning id", slug, name, fakeTools(c.t, nil), oauth)
	c.exec("insert into connector_tools(connector_id,name,key,label,enabled,read_only,confirm,meta) values($1,'look',$2,'查看',true,true,false,'{\"summary\":\"system\"}')", id, slug+"__look")
	c.exec("insert into agent_tools(agent_id,tool,connector_id) values($1,$2,$3)", c.agent, slug+"__look", id)
	return id
}

func lookIn(slug, id, system string) block {
	return callBlock("tool_use", id, slug+"__look", map[string]any{"system": system, "wait": 0})
}

// authorize 像员工一样点开授权链接并同意，返回最后看到的页面。
func (c *company) authorize(link string, as *auth.User) (status int, page string) {
	c.t.Helper()
	sessions := auth.New(c.pool, "https://orvia.test")
	mux := http.NewServeMux()
	(&connectors.Handlers{Connectors: c.worker.Connectors, Sessions: sessions, Feishu: c.worker.Feishu, Authorized: c.enqueue.Authorized}).Register(mux)
	signedIn := httptest.NewRecorder()
	if err := sessions.Create(c.t.Context(), signedIn, as.ID); err != nil {
		c.t.Fatal(err)
	}
	get := func(u string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(c.t.Context(), http.MethodGet, u, http.NoBody)
		req.AddCookie(signedIn.Result().Cookies()[0])
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	w := get(link)
	if w.Code != http.StatusFound {
		return w.Code, w.Body.String()
	}
	to, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		c.t.Fatal(err)
	}
	w = get("/api/connectors/oauth/callback?code=c&state=" + url.QueryEscape(to.Query().Get("state")))
	return w.Code, w.Body.String()
}

// authLinks 从最后一段回复里找授权链接，正则和 testenv/seed/orvia_client.py 相同。
func (c *company) authLinks() []string {
	c.t.Helper()
	items := c.page(20, nil).Items
	reply, ok := items[len(items)-1].(*timeline.Assistant)
	if !ok {
		c.t.Fatalf("the reply ends with %q", outline(items))
	}
	return regexp.MustCompile(`https?://[^\s"'\\)]+/api/connectors/oauth/start\?s=[A-Za-z0-9._\-]+`).FindAllString(reply.Text, -1)
}

// 回归：以前缺少授权的结果交给模型，它接着在别的系统里盲查几十次。
// 现在这一批做完就停下，由系统给出链接；全部授权之后自动接着回答。
func TestMissingAuthorizationEndsTheReply(t *testing.T) {
	t.Parallel()
	model := &fakeModel{turns: []turn{
		{blocks: []block{
			textBlock("我查", "一下。"),
			lookIn("wiki", "a", "制度"), lookIn("git", "b", "代码"),
			lookIn("wiki", "c", "流程"), look("d", "财务", 5),
		}},
		{blocks: []block{lookIn("wiki", "e", "制度")}},
		{blocks: []block{textBlock("查到", "了")}},
	}}
	c := newCompany(t, model, nil)
	c.oauthConnector("wiki", "知识库")
	c.oauthConnector("git", "代码库")
	c.send("查一下")
	c.work()
	if len(model.turns) != 2 {
		t.Fatalf("the model was called again: %d turns left", len(model.turns))
	}
	stopped := []string{
		"员工：查一下", "回复：我查一下。", "工具：知识库 · 查看制度✗", "工具：代码库 · 查看代码✗", "工具：知识库 · 查看流程✗", "工具：示例 · 查看财务",
		"回复：需要先授权下面几个系统：\n\n- 「知识库」：[去授权](链接)\n- 「代码库」：[去授权](链接)\n\n授权后我会接着回答。",
	}
	c.agree(stopped...)
	links := c.authLinks()
	if len(links) != 2 {
		t.Fatalf("links = %q", links)
	}

	// 别人打开这个链接，不能授权，也不会让对话继续。
	other := &auth.User{ID: c.id("insert into users(name) values('小李') returning id"), Name: "小李"}
	if status, page := c.authorize(links[0], other); status != http.StatusForbidden || !strings.Contains(page, "不是发给你的") {
		t.Fatalf("someone else opened the link: %d %s", status, page)
	}
	// 只授权了一个，继续等。
	if status, page := c.authorize(links[0], c.me); status != http.StatusOK || !strings.Contains(page, "已授权「知识库」。可以回到对话里继续了") {
		t.Fatalf("%d %s", status, page)
	}
	c.agree(stopped...)
	if status, page := c.authorize(links[1], c.me); status != http.StatusOK || !strings.Contains(page, "已授权「代码库」。智能体会接着回答刚才的问题") {
		t.Fatalf("%d %s", status, page)
	}
	c.work()
	c.agree(append(stopped, "员工：授权好了，请继续回答刚才的问题。", "工具：知识库 · 查看制度", "回复：查到了")...)
	if via := c.id("select string_agg(via, ' ' order by created_at) from user_messages"); via != "web authorization" {
		t.Fatal(via)
	}

	// 发给模型的对话里，工具结果之后是系统写的回复，再接员工的消息。
	var sent []struct {
		Role    string
		Content []struct{ Type string }
	}
	if err := json.Unmarshal([]byte(model.messages), &sent); err != nil {
		t.Fatal(err, model.messages)
	}
	var shape []string
	for _, m := range sent[:5] {
		shape = append(shape, m.Role+" "+m.Content[0].Type)
	}
	if got := strings.Join(shape, ", "); got != "user text, assistant text, user tool_result, assistant text, user text" {
		t.Fatal(got)
	}
	// 再点一次链接只是重新授权，不会再补一条。
	if _, page := c.authorize(links[1], c.me); !strings.Contains(page, "可以回到对话里继续了") {
		t.Fatal(page)
	}
	if n := c.id("select count(*)::text from user_messages"); n != "2" {
		t.Fatalf("%s messages", n)
	}
}

// 员工在回复还没结束时就授权好了：run 结束时发现不缺了，接着回答。
func TestAuthorizedBeforeTheReplyEnds(t *testing.T) {
	t.Parallel()
	c := newCompany(t, &fakeModel{turns: []turn{
		{blocks: []block{lookIn("wiki", "a", "制度")}},
		{blocks: []block{textBlock("查到", "了")}},
	}}, nil)
	wiki := c.oauthConnector("wiki", "知识库")
	// 系统写的文字一推送出去，就当作员工已经授权。
	c.exec(`create function authorized() returns trigger language plpgsql as $$ begin
 update runs set blocked_on = nullif(array_remove(blocked_on, '` + wiki + `'), '{}') where id = new.run_id and new.data->'content'->0->>'text' like '需要先授权%';
 return new; end $$`)
	c.exec("create trigger authorized after insert on messages for each row execute function authorized()")
	c.send("查一下")
	c.work()
	if got := c.id("select via || ' ' || status from user_messages order by created_at desc limit 1"); got != "authorization pending" {
		t.Fatal(got)
	}
	c.work()
	if got := outline(c.page(20, nil).Items); got[len(got)-1] != "回复：查到了" {
		t.Fatalf("items = %q", got)
	}
}

// 回归：没能记下在等哪些授权时，这次回复失败，不给链接，也不会自己接着回答。
func TestReplyFailsWhenTheWaitIsNotRecorded(t *testing.T) {
	t.Parallel()
	model := &fakeModel{turns: []turn{
		{blocks: []block{lookIn("wiki", "a", "制度")}}, {blocks: []block{textBlock("不该", "调用")}},
	}}
	c := newCompany(t, model, nil)
	c.oauthConnector("wiki", "知识库")
	c.exec("alter table runs add constraint reject_block check (blocked_on is null)")
	c.send("查一下")
	c.work()
	c.agree("员工：查一下", "工具：知识库 · 查看制度✗", "提示："+runs.DefaultUserError)
	if got := c.id("select status || (select count(*) from user_messages) from runs"); got != "failed1" || len(model.turns) != 1 {
		t.Fatalf("%s, %d turns left", got, len(model.turns))
	}
}
