package conversations

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"orvia/internal/access"
	"orvia/internal/auth"
	"orvia/internal/chat"
	"orvia/internal/confirmations"
	"orvia/internal/platform/apperr"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
	"orvia/internal/runs"
)

const maxMessage = 20_000

type Handlers struct {
	Conversations *Service
	Sessions      *auth.Sessions
	Access        *access.Access
	Runs          *runs.Enqueuer
	Confirmations *confirmations.Service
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
	mux.Handle("POST /api/conversations/{id}/stop", s.Required(h.stop))
	mux.Handle("GET /api/conversations/{id}/timeline", s.Required(h.timeline))
	mux.Handle("GET /api/conversations/{id}/stream", s.Required(h.stream))
	mux.Handle("POST /api/confirmations/{id}", s.Required(h.decide))
}

func (h *Handlers) agents(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	list, err := h.Conversations.Agents(r.Context())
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

const (
	maxUIStates     = 10
	maxUIStateBytes = 32 << 10
)

func validUIStates(states []chat.UIState) bool {
	size := 0
	for _, s := range states {
		size += len(s.Values) + len(s.Shown)
		if len(s.Values) == 0 || s.Values[0] != '{' {
			return false
		}
	}
	return len(states) <= maxUIStates && size <= maxUIStateBytes
}

func (h *Handlers) send(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		Text  string         `json:"text"`
		Files []string       `json:"files"`
		UI    []chat.UIState `json:"ui"`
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
	if !validUIStates(body.UI) {
		return httpx.BadRequest("图形里填的内容太多了，请直接写在消息里")
	}
	messageID, err := h.Runs.EnqueueWeb(r.Context(), u, id, runs.WebMessage{Text: text, Files: body.Files, UI: body.UI})
	if err != nil {
		if _, ok := apperr.As(err); ok && !errors.Is(err, runs.ErrScheduled) {
			return err
		}
		return httpx.BadRequest("没能发到飞书：" + err.Error())
	}
	if messageID == "" {
		return httpx.NotFound()
	}
	return httpx.JSON(w, http.StatusCreated, map[string]string{"messageId": messageID})
}

func (h *Handlers) stop(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	ok, err := h.Runs.Stop(r.Context(), u, id)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound()
	}
	return httpx.OK(w, map[string]bool{"ok": true})
}

func (h *Handlers) decide(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	id, err := httpx.UUID(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		Decision confirmations.Status `json:"decision"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		return err
	}
	if body.Decision != confirmations.StatusConfirmed && body.Decision != confirmations.StatusCancelled {
		return httpx.BadRequest("Bad Request")
	}
	ok, err := h.Confirmations.DecideFromWeb(r.Context(), u.ID, id, body.Decision)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]bool{"ok": ok})
}

func (h *Handlers) timeline(w http.ResponseWriter, r *http.Request, u *auth.User) error {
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
	params := r.URL.Query()
	limit := 20
	if params.Has("limit") {
		limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return httpx.BadRequest("每页可加载 1 到 100 条回复")
		}
	}
	var before *string
	if params.Has("before") {
		v := params.Get("before")
		if !httpx.IsUUID(v) {
			return httpx.BadRequest("分页位置无效，请刷新页面")
		}
		before = &v
	}
	snapshot, err := h.Conversations.Timeline(ctx, id, limit, before)
	if err != nil {
		return err
	}
	return httpx.OK(w, snapshot)
}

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
	var sent int64
	if after == "" {
		sent, err = h.Conversations.liveCursor(ctx, id)
		if err != nil {
			return err
		}
	} else {
		sent, err = strconv.ParseInt(after, 10, 64)
		if err != nil || sent < 0 {
			return httpx.BadRequest("实时消息的位置无效，请刷新页面")
		}
	}

	wake := make(chan struct{}, 1)
	off := h.Hub.SubscribeKey(notify.Conv, id, func(string) {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	defer off()
	if err := h.Hub.Ready(ctx); err != nil {
		return nil
	}

	sse := httpx.OpenSSE(w)
	send := func() error {
		list, err := h.Conversations.pushesAfter(ctx, id, sent)
		if errors.Is(err, errResync) {
			_ = sse.Reset("resync")
			return err
		}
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
		case <-h.Hub.Done():
			return nil
		case <-beat.C:
			if send() != nil || sse.Ping() != nil {
				return nil
			}
		case <-wake:
			if send() != nil {
				return nil
			}
		}
	}
}
