package conversations

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"orvia/internal/access"
	"orvia/internal/actions"
	"orvia/internal/auth"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
	"orvia/internal/runs"
)

const maxMessage = 20_000

// Handlers are the HTTP side: they parse requests, call the services and write responses.
type Handlers struct {
	Conversations *Service
	Sessions      *auth.Sessions
	Access        *access.Access
	Runs          *runs.Enqueuer
	Actions       *actions.Service
	Hub           *notify.Hub
}

func (h *Handlers) Register(mux *http.ServeMux) {
	s := h.Sessions
	mux.Handle("GET /api/agents", s.Required(h.agents))
	mux.Handle("GET /api/conversations", s.Required(h.list))
	mux.Handle("POST /api/conversations", s.Required(h.create))
	mux.Handle("PATCH /api/conversations/{id}", s.Required(h.rename))
	mux.Handle("DELETE /api/conversations/{id}", s.Required(h.remove))
	mux.Handle("POST /api/conversations/{id}/messages", s.Required(h.send))
	mux.Handle("GET /api/conversations/{id}/tool-calls/{callId}", s.Required(h.toolCall))
	mux.Handle("GET /api/conversations/{id}/stream", s.Required(h.stream))
	mux.Handle("POST /api/runs/{id}/abort", s.Required(h.abort))
	mux.Handle("POST /api/actions/{id}", s.Required(h.decide))
}

func (h *Handlers) agents(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Conversations.Agents(r.Context(), u.TenantID)
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Conversations.List(r.Context(), u)
	if err != nil {
		return err
	}
	return httpx.OK(w, list)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var body struct {
		AgentID string `json:"agentId"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		return err
	}
	v, err := h.Conversations.Create(r.Context(), u, body.AgentID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, v)
}

func (h *Handlers) rename(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		Title string `json:"title"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		return err
	}
	if err := h.Conversations.Rename(r.Context(), u, id, body.Title); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Conversations.Remove(r.Context(), u, id); err != nil {
		return err
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) send(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		Text  string   `json:"text"`
		Files []string `json:"files"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		return err
	}
	text := strings.TrimSpace(body.Text)
	if text == "" && len(body.Files) == 0 {
		return httpx.BadRequest("消息不能为空")
	}
	if len(body.Files) > 10 {
		return httpx.BadRequest("一次最多发 10 个文件")
	}
	seen := map[string]bool{}
	files := body.Files[:0]
	for _, f := range body.Files {
		if !httpx.IsUUID(f) {
			return httpx.BadRequest("附件不存在")
		}
		if !seen[f] {
			seen[f] = true
			files = append(files, f)
		}
	}
	body.Files = files
	if utf8.RuneCountInString(text) > maxMessage {
		return httpx.BadRequest("消息太长了")
	}
	runID, err := h.Runs.EnqueueWeb(r.Context(), u, id, text, body.Files)
	if err != nil {
		if _, ok := apperr.As(err); ok && !errors.Is(err, runs.ErrScheduled) {
			return err
		}
		return httpx.BadRequest("没能发到飞书：" + err.Error())
	}
	if runID == "" {
		return httpx.NotFound()
	}
	return httpx.JSON(w, http.StatusCreated, map[string]string{"runId": runID})
}

// toolCall is the full output of one tool call, for opening a source in the side panel.
func (h *Handlers) toolCall(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	conv, err := h.Access.Conversation(r.Context(), u, id)
	if err != nil {
		return err
	}
	if conv == nil {
		return httpx.NotFound()
	}
	text, err := h.Conversations.ToolOutput(r.Context(), id, r.PathValue("callId"))
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]string{"text": text})
}

func (h *Handlers) abort(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	ok, err := h.Runs.Abort(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound()
	}
	return httpx.JSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

func (h *Handlers) decide(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		Decision string `json:"decision"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		return err
	}
	if body.Decision != "confirmed" && body.Decision != "cancelled" {
		return httpx.BadRequest("Bad Request")
	}
	ok, err := h.Actions.DecideFromWeb(r.Context(), u.ID, id, body.Decision)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]bool{"ok": ok})
}

// stream is server-sent events: the conversation's events after Last-Event-ID (or ?after=), then live ones.
// It listens before reading, and every notification makes it read on from the last id it sent, so nothing falls in
// the gap between replay and live.
func (h *Handlers) stream(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	conv, err := h.Access.Conversation(ctx, u, id)
	if err != nil {
		return err
	}
	if conv == nil {
		return httpx.NotFound()
	}
	after := r.Header.Get("last-event-id")
	if after == "" {
		after = r.URL.Query().Get("after")
	}
	sent, _ := strconv.ParseInt(after, 10, 64)

	wake := make(chan struct{}, 1)
	off := h.Hub.Subscribe(notify.Conv, func(payload string) {
		if payload == id || payload == notify.Resync {
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	})
	defer off()
	if err := h.Hub.Ready(ctx); err != nil {
		return nil
	}

	sse := httpx.OpenSSE(w)
	send := func() error {
		list, err := h.Conversations.Events(ctx, id, sent)
		if err != nil {
			return err
		}
		for _, e := range list {
			raw, _ := json.Marshal(e)
			if err := sse.Send(raw, e.ID); err != nil {
				return err
			}
			sent = e.ID
		}
		return nil
	}
	if err := send(); err != nil {
		return nil
	}
	_ = sse.Event("ready", "{}")
	beat := httpx.Heartbeat()
	defer beat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-beat.C:
			if sse.Ping() != nil {
				return nil
			}
		case <-wake:
			if send() != nil {
				return nil
			}
		}
	}
}
