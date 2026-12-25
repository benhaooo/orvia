package feishu

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMessageText(t *testing.T) {
	ms := []mention{{key: "@_user_1", name: "Orvia", openID: "bot"}, {key: "@_user_2", name: "小王", openID: "ou_2"}, {key: "@_user_10", name: "老李", openID: "ou_10"}}
	got, ok := MessageText("text", `{"text":"@_user_1 帮我问 @_user_2 和 @_user_10"}`, ms, "bot")
	if !ok || got != "帮我问 @小王 和 @老李" {
		t.Fatalf("text: %q", got)
	}
	post := `{"zh_cn":{"title":"标题","content":[[{"tag":"at","user_id":"@_user_1"},{"tag":"text","text":" 看看 "},{"tag":"a","text":"链接","href":"x"}],[{"tag":"text","text":"第二行"}]]}}`
	got, ok = MessageText("post", post, ms, "bot")
	if !ok || got != "标题\n 看看 链接\n第二行" {
		t.Fatalf("post: %q", got)
	}
	if _, ok := MessageText("image", `{}`, nil, "bot"); ok {
		t.Fatal("image should be unsupported")
	}
}

func TestCards(t *testing.T) {
	var c map[string]any
	if err := json.Unmarshal([]byte(ReplyCard(ReplyCardState{Streaming: true})), &c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ReplyCard(ReplyCardState{Streaming: true}), "思考中…") {
		t.Fatal("placeholder text missing")
	}
	card := ConfirmCard(ConfirmState{ActionID: "a1", Title: "发送消息", Body: "x", Status: "pending"})
	if !strings.Contains(card, `"orvia":"confirm"`) || !strings.Contains(card, `"id":"a1"`) || !strings.Contains(card, "等待确认") {
		t.Fatalf("confirm card: %s", card)
	}
	if long := ReplyCard(ReplyCardState{Text: strings.Repeat("字", 20000)}); !strings.Contains(long, "已截断") {
		t.Fatal("long text not truncated")
	}
	linkCard := LinkAccountCard("https://orvia.test/me")
	if err := json.Unmarshal([]byte(linkCard), &c); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"先关联你的账号", "在个人页面关联飞书后就能在这里提问", "去关联", "https://orvia.test/me"} {
		if !strings.Contains(linkCard, want) {
			t.Fatalf("link account card missing %q: %s", want, linkCard)
		}
	}
}

func TestScopesFollowTheToolsThatAreOn(t *testing.T) {
	got := ScopesFor([]string{"search_docs", "read_doc"})
	want := []string{"offline_access", "auth:user.id:read", "search:docs:read", "docx:document:readonly", "wiki:wiki:readonly"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got %v", got)
	}
	if got := ScopesFor(nil); len(got) != len(BaseScopes) {
		t.Errorf("nothing on asks only the base scopes: %v", got)
	}
	for _, tool := range Pack {
		for _, s := range tool.Scopes {
			if ScopeLabels[s] == "" {
				t.Errorf("%s: scope %s has no label for the admin", tool.Name, s)
			}
		}
	}
}
