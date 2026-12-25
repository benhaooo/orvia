package connectors

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"orvia/internal/agent"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/tokens"
	"orvia/internal/platform/tooldesc"
	"orvia/internal/tools"
)

type RunTools struct {
	Tools []*agent.Tool
	// 用到的连接器的使用说明。
	Guides []tools.Guide
	live   []*liveConnector
}

func (r *RunTools) Close() {
	for _, l := range r.live {
		l.close()
	}
}

type liveConnector struct {
	c         query.Connector
	header    func(context.Context) (http.Header, error)
	needsAuth *atomic.Bool

	// 保护 sess，和 c 里的 Status、StatusDetail。
	mu   sync.Mutex
	sess *session
}

func (l *liveConnector) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sess != nil {
		l.sess.Close()
		l.sess = nil
	}
}

func (l *liveConnector) drop(s *session) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sess == s {
		l.sess.Close()
		l.sess = nil
	}
}

// ForRun 按启用状态构建智能体可用的连接器工具；定时任务没有人能确认，所以不提供需要确认的工具。
// 结果不随提问的人变化：群聊里换人发言，工具列表和说明不变，请求开头的缓存才能接着用。提问的人只用于执行时的身份和授权。
func (s *Service) ForRun(ctx context.Context, tc *tools.Context, names []string) *RunTools {
	rt := &RunTools{}
	if len(names) == 0 || tc.UserID == "" {
		return rt
	}
	rows, err := s.q.RunConnectorTools(ctx, names)
	if err != nil {
		slog.Warn("connector tools", "err", err)
		return rt
	}
	p := s.PersonOf(ctx, tc.UserID, tc.UserName)
	byID := map[string]*liveConnector{}
	for _, r := range rows {
		c := r.Connector
		if tc.Unattended() && r.Confirm {
			continue
		}
		l := byID[c.ID]
		if l == nil {
			l = &liveConnector{c: c, needsAuth: &atomic.Bool{}}
			l.header = s.headerFunc(&l.c, p, l.needsAuth)
			byID[c.ID] = l
			rt.live = append(rt.live, l)
			rt.Guides = append(rt.Guides, tools.Guide{System: c.Name, Text: c.Instructions})
		}
		rt.Tools = append(rt.Tools, s.tool(l, r, tc.UserID))
	}
	return rt
}

func (s *Service) tool(l *liveConnector, r query.RunConnectorToolsRow, userID string) *agent.Tool {
	var params map[string]any
	if json.Unmarshal(r.InputSchema, &params) != nil || params == nil {
		params = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	if params["type"] == nil {
		params["type"] = "object"
	}
	desc := r.Description
	if desc == "" {
		desc = r.Label
	}
	if r.Note != "" {
		desc += "\n\n" + r.Note
	}
	c := &l.c
	label := c.Name + " · " + r.Label
	meta := tooldesc.Parse(r.Meta)
	t := &agent.Tool{
		Name:        r.Key,
		Label:       label,
		Kind:        cmp.Or(meta.Kind, guessKind(r.Name, r.ReadOnly)),
		Summary:     tooldesc.Arg(meta.Summary),
		ConnectorID: &c.ID,
		Description: cutRunes(desc, 4000),
		Parameters:  params,
		// 串行保护的是有副作用的调用之间的先后顺序。只读标记来自 MCP 的 readOnlyHint，未声明按非只读处理。
		Sequential: !r.ReadOnly,
	}
	// authorized 在动手之前检查授权，缺少时就不用连接服务，也不用先请员工确认。
	authorized := func(ctx context.Context) error {
		if c.Auth != AuthUserOAuth {
			return nil
		}
		_, err := s.accessToken(ctx, c, userID)
		if errors.Is(err, tokens.ErrUnauthorized) {
			return unauthorized(c)
		}
		return err
	}
	// run 调用工具。shown 是写在确认卡片上的结果。
	run := func(ctx context.Context, args json.RawMessage) (_ agent.Result, shown string, _ error) {
		res, err := s.call(ctx, l, r.Name, args)
		if err != nil {
			if c.Auth == AuthUserOAuth && (l.needsAuth.Load() || errors.Is(err, errUnauthorized)) {
				l.needsAuth.Store(false)
				if err := (grant{s, c, userID}).Delete(context.WithoutCancel(ctx), s.q); err != nil {
					slog.Warn("delete a refused token", "connector", c.ID, "err", err)
				}
				return agent.Result{}, "授权已失效", unauthorized(c)
			}
			why := cleanError(err, c.Url)
			if errors.Is(err, errUnauthorized) {
				why = "服务拒绝了请求（认证失败），需要管理员检查连接器的凭据"
			}
			return agent.Result{}, why, fmt.Errorf("调用「%s」失败：%s", label, why)
		}
		text := resultText(res)
		if res.IsError {
			return agent.Result{}, cutRunes(text, 200), errors.New(cmp.Or(text, "工具返回了错误"))
		}
		return agent.Result{Text: cmp.Or(text, "（没有返回内容）"), Details: map[string]any{"connector": c.Name, "tool": r.Name}}, "", nil
	}
	if r.Confirm {
		t.Prepare = func(ctx context.Context, args json.RawMessage) (*agent.Proposal, error) {
			if err := authorized(ctx); err != nil {
				return nil, err
			}
			return &agent.Proposal{
				Title: label, Body: confirmBody(c.Name, r.Label, meta, args),
				Run: func(ctx context.Context) (agent.Result, string, error) { return run(ctx, args) },
			}, nil
		}
	} else {
		t.Execute = func(ctx context.Context, args json.RawMessage) (agent.Result, error) {
			if err := authorized(ctx); err != nil {
				return agent.Result{}, err
			}
			res, _, err := run(ctx, args)
			return res, err
		}
	}
	return t
}

func unauthorized(c *query.Connector) error {
	return &agent.UnauthorizedError{Target: c.ID, System: c.Name}
}

var (
	sends  = regexp.MustCompile(`(?i)send|post|notify|reply|message`)
	writes = regexp.MustCompile(`(?i)create|update|write|edit|delete|remove|add|set|upload`)
)

// guessKind 给没有声明类别的工具猜一个，多数现成的 MCP 服务都没有声明。类别只影响图标和形象的动作，猜错了也不要紧。
func guessKind(name string, readOnly bool) tooldesc.Kind {
	switch {
	case readOnly:
		return tooldesc.KindSearch
	case sends.MatchString(name):
		return tooldesc.KindSend
	case writes.MatchString(name):
		return tooldesc.KindWrite
	}
	return tooldesc.KindSearch
}

// call 执行工具调用，必要时懒加载建立连接；调用出错会丢弃当前会话以便下次自动重连。
func (s *Service) call(ctx context.Context, l *liveConnector, name string, args json.RawMessage) (*mcp.CallToolResult, error) {
	c := &l.c
	timeout := time.Duration(c.TimeoutSeconds) * time.Second
	l.mu.Lock()
	sess := l.sess
	if sess == nil {
		var err error
		sess, err = connect(ctx, endpoint{URL: c.Url, Transport: c.Transport, Header: l.header, Timeout: timeout})
		if err != nil {
			l.mu.Unlock()
			if !errors.Is(err, errUnauthorized) && !l.needsAuth.Load() && ctx.Err() == nil {
				s.health(ctx, l, false, "连接失败："+cleanError(err, c.Url))
			}
			return nil, err
		}
		l.sess = sess
	}
	l.mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := sess.cs.CallTool(cctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		l.drop(sess)
		if sess.unauthorized.Load() {
			return nil, errUnauthorized
		}
		if cctx.Err() != nil && ctx.Err() == nil {
			return nil, fmt.Errorf("超过 %d 秒没有返回", c.TimeoutSeconds)
		}
		return nil, err
	}
	s.health(ctx, l, true, "")
	return res, nil
}

// health 记下连接器是否正常，没有变化时不写库。同一个连接器的几次调用可能同时进行。
func (s *Service) health(ctx context.Context, l *liveConnector, ok bool, detail string) {
	status, d := "ok", (*string)(nil)
	if !ok {
		status, d = "error", &detail
	}
	l.mu.Lock()
	c := &l.c
	same := c.Status == status && (ok || (c.StatusDetail != nil && *c.StatusDetail == detail))
	c.Status, c.StatusDetail = status, d
	l.mu.Unlock()
	if same {
		return
	}
	if err := s.q.SetConnectorHealth(context.WithoutCancel(ctx), query.SetConnectorHealthParams{ID: c.ID, Status: status, Detail: d}); err != nil {
		slog.Warn("connector health", "err", err)
	}
}

func confirmBody(connector, tool string, desc tooldesc.Desc, args json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(args, &m)
	b := strings.Builder{}
	b.WriteString("**系统**：" + connector + "\n\n**操作**：" + tool)
	if lines := desc.ConfirmLines(m); len(lines) > 0 {
		return b.String() + "\n\n" + strings.Join(lines, "\n\n")
	}
	if len(m) == 0 {
		return b.String()
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b.WriteString("\n\n**参数**：")
	for _, k := range keys {
		var v string
		if s, ok := m[k].(string); ok {
			v = s
		} else {
			raw, _ := json.Marshal(m[k])
			v = string(raw)
		}
		v = strings.ReplaceAll(cutRunes(v, 500), "\n", " ")
		b.WriteString("\n- " + k + "：" + v)
	}
	return b.String()
}
