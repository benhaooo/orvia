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

// The wire protocols we speak. Other vendors offer one of these, so they need no adapter of their own.
const (
	APIOpenAI    = "openai-completions"
	APIAnthropic = "anthropic-messages"
	APIGoogle    = "google-generative-ai"
)

// ModelConfig is how an agent (or the deployment default) names its model. Stored as agents.model.
type ModelConfig struct {
	// API is openai, anthropic or google; empty means "guess from the provider" (anthropic, google/gemini, else openai).
	API      string `json:"api,omitempty"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl,omitempty"`
	// Vision: the model accepts images. Tools only hand it pictures when this is on.
	Vision bool `json:"vision,omitempty"`
	// ContextWindow is how many tokens the model takes in one request; 0 means known, else DefaultContextWindow.
	ContextWindow int `json:"contextWindow,omitempty"`
	// CompactLimit is how long the conversation may grow before it is summarized, for models that use a long
	// context less well than their window suggests; 0 means DefaultCompactLimit.
	CompactLimit int `json:"compactLimit,omitempty"`
}

// Request is one model call.
type Request struct {
	System   string
	Messages []Message
	Tools    []ToolSpec
}

// ToolSpec is what the model is told about a tool.
type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// Delta is a piece of streamed output.
type Delta struct {
	Thinking bool
	Text     string
}

// Model streams one assistant message. It never returns an error: failures come back as a message with
// StopReason error (or aborted when ctx ended), so they are stored like any other turn.
type Model interface {
	Stream(ctx context.Context, req Request, onDelta func(Delta)) Message
}

// Price is US dollars per million tokens.
type Price struct{ Input, Output, CacheRead, CacheWrite float64 }

var prices = map[string]Price{
	"deepseek-v4-flash": {Input: 0.14, Output: 0.28, CacheRead: 0.0028},
	"deepseek-v4-pro":   {Input: 0.435, Output: 0.87, CacheRead: 0.003625},
}

// contextWindows are the windows of models we have checked (the provider's own error states it).
var contextWindows = map[string]int{
	"deepseek-v4-flash": 1_048_576,
	"deepseek-v4-pro":   1_048_576,
}

// Window is the model's context window: as configured, else as known, else 0 (DefaultContextWindow applies).
func (c ModelConfig) Window() int {
	if c.ContextWindow > 0 {
		return c.ContextWindow
	}
	return contextWindows[c.Model]
}

var defaultBaseURLs = map[string]string{
	"deepseek":  "https://api.deepseek.com",
	"openai":    "https://api.openai.com/v1",
	"anthropic": "https://api.anthropic.com",
	"google":    "https://generativelanguage.googleapis.com/v1beta",
	"gemini":    "https://generativelanguage.googleapis.com/v1beta",
}

// NewModel builds the client for a model configuration.
func NewModel(cfg ModelConfig, apiKey string, maxTokens int) (Model, error) {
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
	info := modelInfo{api: api, provider: cfg.Provider, model: cfg.Model, baseURL: base, apiKey: apiKey, maxTokens: maxTokens, price: prices[cfg.Model]}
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
	case "anthropic":
		return APIAnthropic
	case "google", "gemini":
		return APIGoogle
	}
	return APIOpenAI
}

// ValidAPI reports whether an agent's configured API name is one we speak (empty = guess).
func ValidAPI(api string) bool {
	switch strings.ToLower(api) {
	case "", "openai", "anthropic", "google", "gemini", APIOpenAI, APIAnthropic, APIGoogle:
		return true
	}
	return false
}

type modelInfo struct {
	api, provider, model, baseURL, apiKey string
	maxTokens                             int
	price                                 Price
}

// newMessage is an empty assistant message from this model.
func (m modelInfo) newMessage() Message {
	return Message{Role: RoleAssistant, Content: Content{}, API: m.api, Provider: m.provider, Model: m.model, Usage: &Usage{}, Timestamp: now()}
}

// finish fills in totals and cost.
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

// fail turns an error into the message's end state.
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

// post sends a JSON request and returns the streaming response, or an error with the provider's message.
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

// providerError pulls the message out of an error body ({"error":{"message"}} and friends).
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

// readSSE calls fn with the data of each server-sent event (multi-line data joined), until the stream ends.
// "[DONE]" ends the stream.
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

// parseArgs reads streamed tool arguments; invalid or empty JSON becomes an empty object.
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

// argsJSON is the arguments as the model sent them (an object, never null).
func argsJSON(args map[string]any) string {
	if args == nil {
		return "{}"
	}
	b, _ := json.Marshal(args)
	return string(b)
}

// appendText adds streamed text to the last block if it is of the same kind, else starts a new one.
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
