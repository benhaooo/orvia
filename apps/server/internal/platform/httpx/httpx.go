// Package httpx holds the small pieces every HTTP handler uses: JSON in and out, errors in the shape the web app
// reads ({ statusCode, message, error }), server-sent events, and request ids.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"orvia/internal/platform/apperr"
)

// Error is an HTTP error with a message for people. Handlers return it; anything else becomes a 500.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func BadRequest(msg string) *Error { return &Error{http.StatusBadRequest, msg} }
func NotFound() *Error             { return &Error{http.StatusNotFound, "Not Found"} }
func Forbidden(msg string) *Error  { return &Error{http.StatusForbidden, msg} }
func Unauthorized() *Error         { return &Error{http.StatusUnauthorized, "Unauthorized"} }

// HandlerFunc is a handler that may fail; the error is written as JSON.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Handle adapts a HandlerFunc.
func Handle(fn HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			WriteError(w, r, err)
		}
	})
}

// WriteError writes err as { statusCode, message, error }. Business errors (apperr) keep their message.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var he *Error
	if !errors.As(err, &he) {
		if ae, ok := apperr.As(err); ok {
			status := map[apperr.Kind]int{apperr.Invalid: http.StatusBadRequest, apperr.NotFound: http.StatusNotFound, apperr.Forbidden: http.StatusForbidden}[ae.Kind]
			he = &Error{status, ae.Msg}
		}
	}
	if he == nil {
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		he = &Error{http.StatusInternalServerError, "Internal server error"}
	}
	JSON(w, he.Status, map[string]any{"statusCode": he.Status, "message": he.Message, "error": http.StatusText(he.Status)})
}

// JSON writes v with a status.
func JSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

// OK writes v with 200.
func OK(w http.ResponseWriter, v any) error { return JSON(w, http.StatusOK, v) }

// RawJSON writes JSON that is already encoded (e.g. built by Postgres).
func RawJSON(w http.ResponseWriter, raw []byte) error {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	_, err := w.Write(raw)
	return err
}

// Decode reads a JSON body (at most 1 MB). An empty body leaves v as is.
func Decode(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return BadRequest("请求读取失败")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return BadRequest("请求格式不正确")
	}
	return nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// UUID returns a path parameter that must be a UUID.
func UUID(r *http.Request, name string) (string, error) {
	v := r.PathValue(name)
	if !uuidRe.MatchString(v) {
		return "", BadRequest("Validation failed (uuid is expected)")
	}
	return strings.ToLower(v), nil
}

// IsUUID reports whether s looks like a UUID.
func IsUUID(s string) bool { return uuidRe.MatchString(s) }

// SSE is an open server-sent events response.
type SSE struct {
	w http.ResponseWriter
	f http.Flusher
}

const heartbeat = 25 * time.Second

// OpenSSE starts an event stream: no buffering by proxies, and a comment every 25 s (see Heartbeat) so idle
// connections stay open.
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

// Heartbeat is a ticker for the keep-alive comment.
func Heartbeat() *time.Ticker { return time.NewTicker(heartbeat) }

// Send writes a data line, with an id when id > 0.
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

// Event writes a named event.
func (s *SSE) Event(name, data string) error {
	_, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, data)
	s.flush()
	return err
}

// Ping writes the keep-alive comment.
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

// Logger logs each request with its status and duration (event streams when they close).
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

// Time formats like JavaScript's Date.toISOString (UTC, milliseconds), as the earlier server did.
type Time struct{ time.Time }

func (t Time) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + t.UTC().Format("2006-01-02T15:04:05.000Z") + `"`), nil
}

// TimePtr is a nullable Time.
func TimePtr(t *time.Time) *Time {
	if t == nil {
		return nil
	}
	return &Time{*t}
}
