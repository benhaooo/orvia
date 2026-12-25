// Package httpx 提供各 HTTP handler 共用的基础能力：JSON 读写、前端约定的错误格式（{ statusCode, message, error }）以及 SSE 事件流。
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"orvia/internal/platform/apperr"
)

type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func BadRequest(msg string) *Error { return &Error{http.StatusBadRequest, msg} }
func NotFound() *Error             { return &Error{http.StatusNotFound, "Not Found"} }
func Forbidden(msg string) *Error  { return &Error{http.StatusForbidden, msg} }
func Unauthorized() *Error         { return &Error{http.StatusUnauthorized, "Unauthorized"} }

type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

func Handle(fn HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			WriteError(w, r, err)
		}
	})
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var he *Error
	if !errors.As(err, &he) {
		if ae, ok := apperr.As(err); ok {
			status := map[apperr.Kind]int{apperr.Invalid: http.StatusBadRequest, apperr.NotFound: http.StatusNotFound, apperr.Forbidden: http.StatusForbidden, apperr.TooMany: http.StatusTooManyRequests}[ae.Kind]
			he = &Error{status, ae.Msg}
		}
	}
	if he == nil {
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		he = &Error{http.StatusInternalServerError, "Internal server error"}
	}
	_ = JSON(w, he.Status, map[string]any{"statusCode": he.Status, "message": he.Message, "error": http.StatusText(he.Status)}) // 响应已经开始写，出错也无处可报。
}

func JSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func OK(w http.ResponseWriter, v any) error { return JSON(w, http.StatusOK, v) }

func RawJSON(w http.ResponseWriter, raw []byte) error {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	_, err := w.Write(raw)
	return err
}

// Decode 读取并解析 JSON 请求体（上限 1 MB）；若请求体为空则保持 v 不变。
func Decode(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return BadRequest("请求读取失败")
	}
	if strings.TrimSpace(string(body)) == "" {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return BadRequest("请求格式不正确")
	}
	return nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func UUID(r *http.Request, name string) (string, error) {
	v := r.PathValue(name)
	if !uuidRe.MatchString(v) {
		return "", BadRequest("Validation failed (uuid is expected)")
	}
	return strings.ToLower(v), nil
}

// ClientIP 返回访问者的地址。请求来自可信代理时，取 X-Forwarded-For 的最后一项：它由代理写入，前面的内容可以被访问者伪造。
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !slices.ContainsFunc(trusted, func(p netip.Prefix) bool { return p.Contains(peer.Unmap()) }) {
		return host
	}
	forwarded := strings.Join(r.Header.Values("x-forwarded-for"), ",")
	last := strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:])
	if ip, err := netip.ParseAddr(last); err == nil {
		return ip.Unmap().String()
	}
	return host
}

func IsUUID(s string) bool { return uuidRe.MatchString(s) }

type SSE struct {
	w http.ResponseWriter
	f http.Flusher
}

const heartbeat = 25 * time.Second

// OpenSSE 开启 SSE 事件流：禁用反向代理缓冲，并配合 Heartbeat 每 25 秒发送一次心跳注释以保持空闲连接不断开。
func OpenSSE(w http.ResponseWriter) *SSE {
	h := w.Header()
	h.Set("content-type", "text/event-stream; charset=utf-8")
	h.Set("cache-control", "no-cache, no-transform")
	h.Set("connection", "keep-alive")
	h.Set("x-accel-buffering", "no")
	w.WriteHeader(http.StatusOK)
	f, _ := w.(http.Flusher)
	s := &SSE{w: w, f: f}
	s.flush()
	return s
}

func Heartbeat() *time.Ticker { return time.NewTicker(heartbeat) }

func (s *SSE) Send(data []byte, id int64) error {
	var err error
	if id > 0 {
		_, err = fmt.Fprintf(s.w, "id: %d\ndata: %s\n\n", id, data)
	} else {
		_, err = fmt.Fprintf(s.w, "data: %s\n\n", data)
	}
	s.flush()
	return err
}

func (s *SSE) Event(name, data string) error {
	_, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, data)
	s.flush()
	return err
}

// 空 id 清除浏览器的 Last-Event-ID，客户端随后使用新快照的游标连接。
func (s *SSE) Reset(name string) error {
	_, err := fmt.Fprintf(s.w, "id:\nevent: %s\ndata: {}\n\n", name)
	s.flush()
	return err
}

func (s *SSE) Ping() error {
	_, err := io.WriteString(s.w, ": ping\n\n")
	s.flush()
	return err
}

func (s *SSE) flush() {
	if s.f != nil {
		s.f.Flush()
	}
}

func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			slog.Debug("http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// Time 按 JavaScript Date.toISOString 格式序列化（UTC、毫秒精度），与早期服务端保持一致。
type Time struct{ time.Time }

func (t Time) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + t.UTC().Format("2006-01-02T15:04:05.000Z") + `"`), nil
}

func TimePtr(t *time.Time) *Time {
	if t == nil {
		return nil
	}
	return &Time{*t}
}
