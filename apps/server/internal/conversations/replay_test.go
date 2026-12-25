package conversations

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"orvia/internal/access"
	"orvia/internal/actions"
	"orvia/internal/auth"
	"orvia/internal/connectors"
	"orvia/internal/feishu"
	"orvia/internal/files"
	"orvia/internal/models"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/runs"
	"orvia/internal/sandbox"
	"orvia/internal/skills"
	"orvia/internal/tasks"
	"orvia/internal/timeline"
)

// company 能真实执行 run：模型、连接器和沙箱是假服务，其余都是正式代码。
type company struct {
	*timelineFixture
	worker  *runs.Worker
	enqueue *runs.Enqueuer
	me      *auth.User

	mu sync.Mutex
	// 执行途中读到的全部快照。
	snaps []Snapshot
}

func newCompany(t *testing.T, model *fakeModel, onOrder func()) *company {
	t.Helper()
	f := fixture(t)
	f.exec("update conversations set kind='web' where id=$1", f.conv)
	f.exec(`update agents set tools='["web_search","computer","demo__look","demo__order"]' where id=$1`, f.agent)

	llm := httptest.NewServer(model)
	t.Cleanup(llm.Close)
	svc := f.id("insert into model_services(name,provider,api,base_url) values('m','custom','anthropic',$1) returning id", llm.URL)
	f.exec("insert into models(service_id,name,model,is_default,context_window,max_output) values($1,'m','m',true,10000,1000)", svc)
	demo := f.id("insert into connectors(slug,name,url,transport) values('demo','示例',$1,'streamable') returning id", fakeTools(t, onOrder))
	f.exec(`insert into connector_tools(connector_id,name,key,label,enabled,read_only,confirm,meta) values
 ($1,'look','demo__look','查看',true,true,false,'{"kind":"read","summary":"system"}'),($1,'order','demo__order','下单',true,false,true,'{}')`, demo)

	box := crypto.New("test")
	fs := feishu.NewService(f.pool, box)
	hub := notify.New(f.pool)
	go hub.Run(t.Context())
	jobs, err := queue.New(f.pool, queue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	computer := sandbox.New(f.pool, box)
	computer.Files, computer.Skills = files.New(f.pool, nil), skills.New(f.pool, nil)
	url := fakeSandbox(t)
	f.exec("update sandbox_settings set enabled=true, api_url=$1, proxy_url=$1, domain='sbx.test'", url)
	w := &runs.Worker{
		Pool: f.pool, Models: models.New(f.pool, box), Notify: hub, Feishu: fs, Actions: actions.New(f.pool, hub),
		Tasks: tasks.New(f.pool), Connectors: connectors.New(f.pool, box, fs, ""), Sandbox: computer, Jobs: jobs.Client,
	}
	w.Listen()
	return &company{
		timelineFixture: f, worker: w, me: &auth.User{ID: f.user, Name: "小王"},
		enqueue: runs.NewEnqueuer(f.pool, jobs, hub, fs, access.New(f.pool, fs)),
	}
}

func (c *company) send(text string) string {
	c.t.Helper()
	id, err := c.enqueue.EnqueueWeb(context.WithoutCancel(c.t.Context()), c.me, c.conv, runs.WebMessage{Text: text})
	if err != nil || id == "" {
		c.t.Error(id, err)
	}
	return id
}

// read 读一张快照并记下来。
func (c *company) read() Snapshot {
	s, err := New(c.pool, nil).Timeline(context.WithoutCancel(c.t.Context()), c.conv, 20, nil)
	if err != nil {
		c.t.Error(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snaps = append(c.snaps, s)
	return s
}

// until 不停地读快照，直到某一项符合条件。
func (c *company) until(what string, ok func(timeline.Item) bool) Snapshot {
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
		if s := c.read(); slices.ContainsFunc(s.Items, ok) {
			return s
		}
	}
	c.t.Error("no snapshot shows " + what)
	return Snapshot{}
}

// confirm 像员工一样，看到确认卡片后同意。
func (c *company) confirm() {
	c.until("a pending confirmation", func(it timeline.Item) bool {
		card, ok := it.(*timeline.Confirm)
		if ok && card.Status == actions.StatusPending {
			_, err := c.worker.Actions.DecideFromWeb(context.WithoutCancel(c.t.Context()), c.me.ID, card.ActionID, string(actions.StatusConfirmed))
			return err == nil
		}
		return false
	})
}

// work 执行一个 run，同时不停地读快照。
func (c *company) work(runID string) {
	c.t.Helper()
	done := make(chan struct{})
	var readers sync.WaitGroup
	// 读一次要来回查询好几次，所以几个一起读，多碰到一些中间状态。
	for range 2 {
		readers.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
					c.read()
				}
			}
		})
	}
	err := c.worker.Work(c.t.Context(), &river.Job[queue.RunArgs]{Args: queue.RunArgs{RunID: runID}})
	close(done)
	readers.Wait()
	if err != nil {
		c.t.Fatal(err)
	}
}

// replay 在一张快照上应用它之后的全部推送，规则和网页一致，返回网页最后看到的内容。
func replay(t *testing.T, s Snapshot, pushes []query.PushesAfterRow) string {
	t.Helper()
	items, states, outputs := s.Items, maps.Clone(s.Runs), s.Outputs
	for _, row := range pushes {
		if row.ID <= s.Cursor {
			continue
		}
		p, err := timeline.Parse(row.Type, row.Data)
		if err != nil {
			t.Fatal(err)
		}
		items = timeline.Apply(items, p)
		switch p := p.(type) {
		case timeline.Run:
			states[p.ID] = p
			if p.End != nil {
				outputs = nil
			}
		case timeline.Outputs:
			outputs = p.Files
		}
	}
	return shown(items, states, outputs)
}

func shown(items []timeline.Item, states map[string]timeline.Run, outputs []sandbox.LiveOutput) string {
	var b strings.Builder
	for _, it := range items {
		raw, _ := json.Marshal(it)
		b.Write(append(raw, '\n'))
	}
	raw, _ := json.Marshal(states)
	fmt.Fprintf(&b, "%s\n正在制作 %d 个文件", raw, len(outputs))
	return b.String()
}

// outline 把条目写成一行，方便在测试里对照。
func outline(items []timeline.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		switch x := it.(type) {
		case *timeline.User:
			out[i] = "员工：" + x.Text + string(x.Status)
		case *timeline.Assistant:
			out[i] = "回复：" + x.Text
		case *timeline.Tool:
			out[i] = "工具：" + x.Label + x.Summary
			if !x.Done {
				out[i] += "…"
			} else if !x.OK {
				out[i] += "✗"
			}
		case *timeline.Confirm:
			out[i] = "确认：" + string(x.Status)
		case *timeline.Files:
			out[i] = "成品："
			for _, f := range x.Files {
				out[i] += f.Name
			}
		case *timeline.Notice:
			out[i] = "提示：" + x.Text
		}
	}
	return out
}

func isWriting(it timeline.Item) bool {
	a, ok := it.(*timeline.Assistant)
	return ok && !a.Done
}

func look(id, system string, wait int) block {
	return callBlock("tool_use", id, "demo__look", map[string]any{"system": system, "wait": wait})
}

// 网页一直开着、中途刷新、结束后才打开，三种情况最后看到的必须完全一样。
func TestPushesAndSnapshotsAgree(t *testing.T) {
	t.Parallel()
	var c *company
	model := &fakeModel{summary: http.StatusOK, turns: []turn{
		{blocks: []block{
			thinkingBlock("想一想"),
			textBlock("我先", "上网", "查一下。"),
			callBlock("server_tool_use", "s1", "web_search", map[string]any{"query": "报告"}), searchResultBlock("s1"),
			textBlock("再看"),
			thinkingBlock("嗯"),
			textBlock("两个", "系统。"),
			// 后开始的先结束，中间一次要确认。
			look("a", "财务", 60), look("b", "销售", 5), callBlock("tool_use", "c", "demo__order", map[string]any{}), look("d", "", 5),
		}},
		{input: 8000, blocks: []block{
			textBlock("开始写。"),
			callBlock("tool_use", "e", "create_file", map[string]any{"path": "outputs/报告.txt", "file_text": "正文"}),
			callBlock("tool_use", "f", "create_file", map[string]any{"path": "outputs/附录.txt", "file_text": "附录"}),
			callBlock("tool_use", "g", "present_files", map[string]any{"paths": []string{"outputs/报告.txt", "outputs/附录.txt"}}),
		}},
		{blocks: []block{look("h", "复核", 5)}},
		{blocks: []block{textBlock("写好了，", "一共两个文件，", "请查收。")}, midway: func() {
			if s := c.until("a half-written reply", isWriting); len(s.Outputs) != 2 {
				t.Errorf("outputs = %v", s.Outputs)
			}
		}},
	}}
	c = newCompany(t, model, func() {
		c.send("加上结论")
		c.until("a waiting message", func(it timeline.Item) bool {
			u, ok := it.(*timeline.User)
			return ok && u.Text == "加上结论" && u.Status == timeline.UserWaiting
		})
	})
	id := c.send("做一份报告")
	c.send("用中文写")
	c.read()
	go c.confirm()
	c.work(id)

	last := c.page(20, nil)
	want := []string{
		"员工：做一份报告", "员工：用中文写",
		"回复：我先上网查一下。", "工具：联网搜索报告", "回复：再看两个系统。",
		"工具：示例 · 查看财务", "工具：示例 · 查看销售", "工具：示例 · 下单", "确认：done", "工具：示例 · 查看✗",
		"员工：加上结论",
		"回复：开始写。", "工具：写文件", "工具：写文件", "工具：交付文件", "工具：整理上下文",
		"工具：示例 · 查看复核",
		"回复：写好了，一共两个文件，请查收。", "成品：报告.txt附录.txt",
	}
	if got := outline(last.Items); !slices.Equal(got, want) {
		t.Fatalf("items = %q", got)
	}
	final := shown(last.Items, last.Runs, last.Outputs)
	pushes, err := query.New(c.pool).PushesAfter(t.Context(), query.PushesAfterParams{ConversationID: c.conv})
	if err != nil {
		t.Fatal(err)
	}
	if got := replay(t, Snapshot{Runs: map[string]timeline.Run{}}, pushes); got != final {
		t.Fatalf("pushes:\n%s\n\nsnapshot:\n%s", got, final)
	}
	for _, snap := range c.snaps {
		before := outline(snap.Items)
		if got := replay(t, snap, pushes); got != final {
			t.Fatalf("snapshot at %d %q, then pushes:\n%s\n\nwant:\n%s", snap.Cursor, before, got, final)
		}
	}
}

// 整理上下文失败时不存消息：正在看的网页能看到它失败，中途刷新也还在原来的位置，结束后刷新就没有了。
func TestFailedCompactionIsOnlyPushed(t *testing.T) {
	t.Parallel()
	const failed = "工具：整理上下文✗"
	want := []string{"员工：继续", "工具：示例 · 查看财务", "工具：示例 · 查看销售", failed, "回复：接着写", "工具：示例 · 查看库存", "回复：好"}
	var c *company
	c = newCompany(t, &fakeModel{summary: http.StatusBadRequest, turns: []turn{
		{blocks: []block{look("a", "财务", 5)}},
		{input: 8000, blocks: []block{look("b", "销售", 5)}},
		{input: 100, blocks: []block{textBlock("接着", "写"), look("c", "库存", 5)}},
		{blocks: []block{textBlock("好", "了")}, midway: func() {
			if got := outline(c.until("a half-written reply", isWriting).Items); !slices.Equal(got, want) {
				t.Errorf("snapshot = %q", got)
			}
		}},
	}}, nil)
	c.work(c.send("继续"))
	if got := outline(c.page(20, nil).Items); slices.Contains(got, failed) {
		t.Fatalf("items = %q", got)
	}
}
