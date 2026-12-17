package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	APIOpenAI    = "openai-completions"
	APIAnthropic = "anthropic-messages"
	APIGoogle    = "google-generative-ai"
)

// ModelConfig 是一次调用所需的全部模型信息。APIKey 必须和 BaseURL 属于同一个模型服务：
// 运行时只能由 models.Resolve 组装，不要把一个服务的密钥配上另一个地址。
type ModelConfig struct {
	// 协议类型（openai、anthropic 或 google）；为空时按 Provider 推断（anthropic、google/gemini，其余按 openai）。
	API      string
	Provider string
	Model    string
	BaseURL  string
	APIKey   string
	Vision   bool
	// 以下三项为 0 时分别使用 DefaultContextWindow、DefaultCompactLimit、defaultOutput。
	ContextWindow int
	CompactLimit  int
	MaxOutput     int
	Price         Price
}

type Request struct {
	System   string
	Messages []Message
	Tools    []ToolSpec
	// 打开模型服务自带的联网搜索，各协议按自己的标准写法声明；服务不支持时由服务决定忽略还是报错。
	WebSearch bool
}

type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any
}

type Schema = map[string]any

func ObjectSchema(props Schema, required ...string) Schema {
	s := Schema{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func StringProp(desc string) Schema { return Schema{"type": "string", "description": desc} }

func EnumProp(desc string, values ...string) Schema {
	s := Schema{"type": "string", "enum": values}
	if desc != "" {
		s["description"] = desc
	}
	return s
}

type Delta struct {
	Thinking bool
	Text     string
	// 服务端工具调用参数接收完（serverToolCall），或拿到结果（serverToolResult）时各推送一次。
	Server *Block
}

// 流式生成一条 assistant 消息。接口本身不返回 error：请求失败会通过 StopReason=error（或 ctx 取消时为 aborted）体现在返回消息中，以便像正常轮次一样持久化。
type Model interface {
	Stream(ctx context.Context, req Request, onDelta func(Delta)) Message
}

// 单价，单位为美元 / 百万 token。
type Price struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

// Room 返回这个模型可用的上下文空间。
func (c ModelConfig) Room() Room {
	return Room{Window: c.ContextWindow, MaxOutput: c.MaxOutput, Limit: c.CompactLimit}
}

var defaultBaseURLs = map[string]string{
	"deepseek":  "https://api.deepseek.com/anthropic",
	"openai":    "https://api.openai.com/v1",
	"anthropic": "https://api.anthropic.com",
	"google":    "https://generativelanguage.googleapis.com/v1beta",
	"gemini":    "https://generativelanguage.googleapis.com/v1beta",
}

func NewModel(cfg ModelConfig) (Model, error) {
	if cfg.Model == "" {
		return nil, errors.New("model is not set")
	}
	api := resolveAPI(cfg)
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = defaultBaseURLs[cfg.Provider]
	}
	if base == "" {
		switch api {
		case APIAnthropic:
			base = defaultBaseURLs["anthropic"]
		case APIGoogle:
			base = defaultBaseURLs["google"]
		default:
			return nil, fmt.Errorf("unknown model %s/%s: set a base URL", cfg.Provider, cfg.Model)
		}
	}
	info := modelInfo{api: api, provider: cfg.Provider, model: cfg.Model, baseURL: base, apiKey: cfg.APIKey, maxTokens: cfg.MaxOutput, price: cfg.Price}
	switch api {
	case APIAnthropic:
		return &anthropicModel{info}, nil
	case APIGoogle:
		return &googleModel{info}, nil
	default:
		deepseek := cfg.Provider == "deepseek" || strings.Contains(base, "deepseek.com")
		return &openaiModel{modelInfo: info, deepseek: deepseek}, nil
	}
}

func resolveAPI(cfg ModelConfig) string {
	switch strings.ToLower(cfg.API) {
	case "anthropic", APIAnthropic:
		return APIAnthropic
	case "google", "gemini", APIGoogle:
		return APIGoogle
	case "openai", APIOpenAI:
		return APIOpenAI
	}
	switch cfg.Provider {
	case "anthropic", "deepseek":
		return APIAnthropic
	case "google", "gemini":
		return APIGoogle
	}
	return APIOpenAI
}

type modelInfo struct {
	api, provider, model, baseURL, apiKey string
	maxTokens                             int
	price                                 Price
}

func (m modelInfo) newMessage() Message {
	return Message{Role: RoleAssistant, Content: Content{}, API: m.api, Provider: m.provider, Model: m.model, Usage: &Usage{}, Timestamp: now()}
}

func (m modelInfo) finish(msg *Message) {
	u := msg.Usage
	if u.TotalTokens == 0 {
		u.TotalTokens = u.Input + u.Output + u.CacheRead + u.CacheWrite
	}
	p := m.price
	u.Cost = Cost{
		Input:      float64(u.Input) * p.Input / 1e6,
		Output:     float64(u.Output) * p.Output / 1e6,
		CacheRead:  float64(u.CacheRead) * p.CacheRead / 1e6,
		CacheWrite: float64(u.CacheWrite) * p.CacheWrite / 1e6,
	}
	u.Cost.Total = u.Cost.Input + u.Cost.Output + u.Cost.CacheRead + u.Cost.CacheWrite
}

func fail(ctx context.Context, msg *Message, err error) {
	if ctx.Err() != nil {
		msg.StopReason = StopAborted
		msg.ErrorMessage = "Request was aborted"
		return
	}
	msg.StopReason = StopError
	msg.ErrorMessage = err.Error()
}

var httpClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	ResponseHeaderTimeout: 3 * time.Minute,
	IdleConnTimeout:       90 * time.Second,
	MaxIdleConnsPerHost:   16,
}}

func post(ctx context.Context, url string, headers map[string]string, body any) (*http.Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		return nil, fmt.Errorf("%d %s", res.StatusCode, providerError(b))
	}
	return res, nil
}

func providerError(b []byte) string {
	var e struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(b, &e) == nil {
		var inner struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(e.Error, &inner) == nil && inner.Message != "" {
			return inner.Message
		}
		var s string
		if json.Unmarshal(e.Error, &s) == nil && s != "" {
			return s
		}
		if e.Message != "" {
			return e.Message
		}
	}
	s := strings.TrimSpace(string(b))
	if len(s) > 500 {
		s = s[:500]
	}
	return s
}

// 逐条解析 SSE 事件并回调 fn（多行 data 会用换行符拼接），直到流结束或遇到 "[DONE]"。
func readSSE(r io.Reader, fn func(event string, data []byte) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	var event string
	var data bytes.Buffer
	dispatch := func() error {
		if data.Len() == 0 {
			event = ""
			return nil
		}
		d := bytes.Clone(data.Bytes())
		data.Reset()
		ev := event
		event = ""
		if string(d) == "[DONE]" {
			return io.EOF
		}
		return fn(ev, d)
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if err := dispatch(); err != nil {
				return ignoreEOF(err)
			}
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(line[5:], " "))
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return ignoreEOF(dispatch())
}

func ignoreEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// 解析流式拼接的工具参数；空字符串或非法 JSON 一律兜底为空对象。
func parseArgs(s string) map[string]any {
	args := map[string]any{}
	if strings.TrimSpace(s) != "" {
		_ = json.Unmarshal([]byte(s), &args)
	}
	if args == nil {
		args = map[string]any{}
	}
	return args
}

// 将工具参数序列化为 JSON 对象字符串（确保不为 null）。
func argsJSON(args map[string]any) string {
	if args == nil {
		return "{}"
	}
	b, _ := json.Marshal(args)
	return string(b)
}

func appendText(msg *Message, thinking bool, s string) {
	n := len(msg.Content)
	if thinking {
		if n > 0 && msg.Content[n-1].Type == "thinking" {
			msg.Content[n-1].Thinking += s
			return
		}
		msg.Content = append(msg.Content, Block{Type: "thinking", Thinking: s})
		return
	}
	if n > 0 && msg.Content[n-1].Type == "text" {
		msg.Content[n-1].Text += s
		return
	}
	msg.Content = append(msg.Content, Block{Type: "text", Text: s})
}
