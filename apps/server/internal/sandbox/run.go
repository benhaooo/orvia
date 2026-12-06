package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"orvia/internal/agent"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
)

const (
	workspace  = "/workspace"
	inputsDir  = workspace + "/inputs"
	outputsDir = workspace + "/outputs"
	skillsDir  = "/skills"
	// maxFile is the largest file the library keeps or hands to the model.
	maxFile = 50 << 20
	// maxDelivered is how many files one run delivers.
	maxDelivered = 10
	// waitForRoom: how long to wait for a free sandbox before giving up.
	waitForRoom = 5 * time.Minute
)

// RunInfo is what a run's sandbox needs to know.
type RunInfo struct {
	TenantID       string
	ConversationID string
	RunID          string
	UserID         string
	// Vision: the run's model can look at images.
	Vision bool
	// SaveToDrive saves a file to the requester's own Feishu cloud drive and returns a link (nil: no Feishu identity).
	SaveToDrive func(ctx context.Context, name string, data []byte) (string, error)
	// OnOutputs is told what outputs/ holds whenever it changes during the run.
	OnOutputs func([]LiveOutput)
}

// LiveOutput is a file in outputs/ while the run is going (not yet kept in the library).
type LiveOutput struct {
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// File is a delivered file, with its content, for the run's sinks to send.
type File struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
	Version  int    `json:"version"`
	Data     []byte `json:"-"`
}

// Run is one run's use of its conversation's sandbox. The sandbox is opened on the first tool call, not before.
type Run struct {
	Tools  []*agent.Tool
	Prompt string

	s      *Service
	st     Settings
	info   RunInfo
	skills []runSkill

	mu          sync.Mutex
	sbx         *Sandbox
	lastConnect time.Time
	inputs      []string
	presented   []File
	outputsSig  string
}

// ForRun prepares the sandbox tools for a run, if the agent has the computer switched on and sandboxes are set up.
// allowed are the skills the agent may use (nil = every enabled skill); comp is the agent's own spec and network.
func (s *Service) ForRun(ctx context.Context, info RunInfo, enabled bool, allowed []string, comp Computer) *Run {
	r := &Run{s: s, info: info}
	if !enabled {
		return r
	}
	st, err := s.Settings(ctx, info.TenantID)
	if err != nil || !st.Ready() {
		return r
	}
	// From here on the settings carry the agent's own template and network.
	m := st.machine(comp)
	st.Template, st.Network, st.AllowDomains = m.Template, m.Network, m.AllowDomains
	r.st = st
	r.skills = s.runSkills(ctx, info.TenantID, allowed)
	r.Tools = r.tools()
	r.Prompt = prompt(st, info.Vision, r.skills)
	return r
}

// Active reports whether the run has sandbox tools.
func (r *Run) Active() bool { return len(r.Tools) > 0 }

// AddInput keeps an attachment in the library and puts it into the sandbox's inputs/ (now, or when it opens).
// It returns the path the model sees.
func (r *Run) AddInput(ctx context.Context, name string, data []byte) (string, error) {
	name = safeName(name)
	rel := "inputs/" + name
	sum := sha256.Sum256(data)
	if _, err := r.s.insertFile(ctx, query.InsertFileParams{TenantID: r.info.TenantID, ConversationID: r.info.ConversationID,
		RunID: nilIfEmpty(r.info.RunID), UserID: nilIfEmpty(r.info.UserID), Source: "input", Path: rel, Name: name,
		MimeType: mimeOf(name), Size: int64(len(data)), Sha256: hex.EncodeToString(sum[:]), Content: data}); err != nil {
		return "", err
	}
	r.mu.Lock()
	r.inputs = append(r.inputs, rel)
	sbx := r.sbx
	r.mu.Unlock()
	if sbx != nil {
		if err := sbx.WriteFile(ctx, workspace+"/"+rel, data); err != nil {
			return "", friendly(err)
		}
	}
	return workspace + "/" + rel, nil
}

// UseInputs puts attachments already in the library (uploaded on the web) into the sandbox, now or when it opens,
// and returns the paths the model sees.
func (r *Run) UseInputs(ctx context.Context, ids []string) ([]string, error) {
	rows, err := r.s.q.InputFiles(ctx, query.InputFilesParams{ConversationID: r.info.ConversationID, Ids: ids})
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	sbx := r.sbx
	var paths []string
	for _, f := range rows {
		r.inputs = append(r.inputs, f.Path)
		paths = append(paths, workspace+"/"+f.Path)
	}
	r.mu.Unlock()
	if sbx != nil {
		for _, f := range rows {
			data, err := r.s.q.LatestFileContent(ctx, query.LatestFileContentParams{ConversationID: r.info.ConversationID, Path: f.Path})
			if err == nil {
				err = sbx.WriteFile(ctx, workspace+"/"+f.Path, data)
			}
			if err != nil {
				return nil, friendly(err)
			}
		}
	}
	return paths, nil
}

// open gives the conversation's sandbox, resuming or creating it on first use.
func (r *Run) open(ctx context.Context) (*Sandbox, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sbx != nil {
		// Each connect restarts the idle timer; refresh it well before it runs out during a long run.
		if time.Since(r.lastConnect) < min(2*time.Minute, r.st.idle()/2) {
			return r.sbx, nil
		}
		sbx, err := r.st.client().Connect(ctx, r.sbx.ID, r.st.idle())
		switch {
		case err == nil:
			// The row says it is in use too: the running count and the cleanup go by it.
			_ = r.s.q.TouchSandbox(ctx, r.info.ConversationID)
			r.sbx, r.lastConnect = sbx, time.Now()
			return r.sbx, nil
		case errors.Is(err, ErrGone):
			// Destroyed meanwhile (by an admin, or the service): open a new one below.
			r.sbx = nil
		default:
			slog.Warn("refresh sandbox", "sandbox", r.sbx.ID, "err", err)
			return r.sbx, nil
		}
	}
	c := r.st.client()
	var sbx *Sandbox
	fresh := false
	row, err := r.s.q.ConversationSandbox(ctx, r.info.ConversationID)
	if err != nil && !db.NoRows(err) {
		return nil, err
	}
	want := machine{Template: r.st.Template, Network: r.st.Network, AllowDomains: r.st.AllowDomains}
	// A row without a sandbox id is a place claimed by a run that died while creating one: nothing to resume.
	live := err == nil && row.KilledAt == nil && row.SandboxID != ""
	if live && (row.Template != want.Template || row.Network != want.key()) {
		// Made for another spec or network (the agent's setup changed, another agent in a group chat, or from before
		// sandboxes recorded theirs): start a new one; the conversation's files are restored into it.
		if kerr := c.Kill(ctx, row.SandboxID); kerr != nil && !errors.Is(kerr, ErrGone) {
			slog.Warn("replace sandbox", "sandbox", row.SandboxID, "err", kerr)
		}
		_ = r.s.q.KillSandboxRow(ctx, r.info.ConversationID)
		live = false
	}
	if live {
		seat := &seat{tenantID: r.info.TenantID, conversationID: r.info.ConversationID, lastUsed: row.LastUsedAt}
		sbx, err = r.s.withRoom(ctx, r.st, seat, func() (*Sandbox, error) { return c.Connect(ctx, row.SandboxID, r.st.idle()) })
		if errors.Is(err, ErrGone) {
			sbx = nil
		} else if err != nil {
			return nil, friendly(err)
		}
	}
	if sbx == nil {
		seat := &seat{tenantID: r.info.TenantID, conversationID: r.info.ConversationID, create: &want}
		sbx, err = r.s.withRoom(ctx, r.st, seat, func() (*Sandbox, error) {
			return c.Create(ctx, CreateOptions{Template: r.st.Template, Idle: r.st.idle(), Network: r.st.Network,
				AllowDomains: r.st.AllowDomains, Metadata: map[string]string{"app": "orvia", "conversationId": r.info.ConversationID}})
		})
		if err != nil {
			return nil, friendly(err)
		}
		fresh = true
		if err := r.s.q.SetSandboxID(ctx, query.SetSandboxIDParams{ConversationID: r.info.ConversationID, SandboxID: sbx.ID}); err != nil {
			r.discard(ctx, c, sbx.ID, true)
			return nil, err
		}
	}
	if err := r.prepare(ctx, sbx, fresh); err != nil {
		// A new sandbox that could not be set up is not kept: the next try starts over and restores the files.
		if fresh {
			r.discard(ctx, c, sbx.ID, true)
		}
		return nil, friendly(err)
	}
	r.sbx, r.lastConnect = sbx, time.Now()
	return sbx, nil
}

// discard destroys a sandbox this run just made, and its row when it was saved.
func (r *Run) discard(ctx context.Context, c *Client, id string, saved bool) {
	kctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := c.Kill(kctx, id); err != nil && !errors.Is(err, ErrGone) {
		slog.Warn("discard sandbox", "sandbox", id, "err", err)
	}
	if saved {
		_ = r.s.q.KillSandboxRow(kctx, r.info.ConversationID)
	}
}

// seat is a place under a tenant's running limit. A conversation's sandbox claims it with its row: a placeholder
// without an id while it is created (create is set), or a fresh last_used_at when a paused one is resumed. A
// preview, belonging to no conversation, claims a row in sandbox_ephemeral for ephemeral.
type seat struct {
	tenantID       string
	conversationID string
	create         *machine
	lastUsed       time.Time
	ephemeral      time.Duration

	ephemeralID string
}

// withRoom claims a seat (waiting, and retrying when the service is full, for up to waitForRoom), then runs start
// outside the lock. When start fails the seat is given back; a preview gives its own back with release.
func (s *Service) withRoom(ctx context.Context, st Settings, seat *seat, start func() (*Sandbox, error)) (*Sandbox, error) {
	deadline := time.Now().Add(waitForRoom)
	for {
		claimed, err := s.claim(ctx, st, seat)
		if err != nil {
			return nil, err
		}
		if claimed {
			sbx, err := start()
			if err == nil {
				return sbx, nil
			}
			s.giveBack(ctx, seat, err)
			if !errors.Is(err, ErrNoCapacity) {
				return nil, err
			}
		}
		if time.Now().After(deadline) {
			return nil, ErrNoCapacity
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// claim counts the tenant's places and takes one when there is room, in one transaction holding the tenant's
// advisory lock: runs and previews starting together, in any process, cannot all see room for one more. The lock
// is held for two statements; creating the sandbox happens after it.
func (s *Service) claim(ctx context.Context, st Settings, seat *seat) (bool, error) {
	claimed := false
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockSandboxRoom(ctx, seat.tenantID); err != nil {
			return err
		}
		conv := seat.conversationID
		if conv == "" {
			conv = "00000000-0000-0000-0000-000000000000"
		}
		n, err := q.ActiveSandboxes(ctx, query.ActiveSandboxesParams{TenantID: seat.tenantID, ConversationID: conv, IdleMinutes: int32(st.IdleMinutes)})
		if err != nil || int(n) >= st.MaxRunning {
			return err
		}
		switch {
		case seat.conversationID == "":
			seat.ephemeralID, err = q.ClaimEphemeral(ctx, query.ClaimEphemeralParams{TenantID: seat.tenantID, Seconds: int32(seat.ephemeral.Seconds())})
		case seat.create != nil:
			err = q.ClaimNewSandbox(ctx, query.ClaimNewSandboxParams{ConversationID: seat.conversationID, TenantID: seat.tenantID,
				Template: seat.create.Template, Network: seat.create.key()})
		default:
			err = q.TouchSandbox(ctx, seat.conversationID)
		}
		claimed = err == nil
		return err
	})
	return claimed && err == nil, err
}

// giveBack returns the seat of a sandbox that did not start.
func (s *Service) giveBack(ctx context.Context, seat *seat, why error) {
	ctx = context.WithoutCancel(ctx)
	var err error
	switch {
	case seat.conversationID == "":
		err = s.release(ctx, seat)
	case seat.create != nil || errors.Is(why, ErrGone):
		err = s.q.KillSandboxRow(ctx, seat.conversationID)
	default:
		err = s.q.RestoreSandboxUse(ctx, query.RestoreSandboxUseParams{ConversationID: seat.conversationID, LastUsedAt: seat.lastUsed})
	}
	if err != nil {
		slog.Warn("give back sandbox place", "conversation", seat.conversationID, "err", err)
	}
}

// release gives back a preview's seat.
func (s *Service) release(ctx context.Context, seat *seat) error {
	if seat.ephemeralID == "" {
		return nil
	}
	return s.q.ReleaseEphemeral(context.WithoutCancel(ctx), seat.ephemeralID)
}

// prepare writes the skills (every time, so they follow deploys) and, into a new sandbox, the conversation's
// attachments and latest delivered files; into a resumed one, only this run's new attachments.
func (r *Run) prepare(ctx context.Context, sbx *Sandbox, fresh bool) error {
	if err := writeSkills(ctx, sbx, r.skills); err != nil {
		return err
	}
	if err := sbx.MakeDir(ctx, outputsDir); err != nil {
		return err
	}
	if err := sbx.MakeDir(ctx, inputsDir); err != nil {
		return err
	}
	if fresh {
		files, err := r.s.q.LatestFiles(ctx, r.info.ConversationID)
		if err != nil {
			return err
		}
		for _, f := range files {
			if err := sbx.WriteFile(ctx, workspace+"/"+f.Path, f.Content); err != nil {
				return err
			}
			_ = r.s.q.TouchFile(ctx, f.ID)
		}
		return nil
	}
	for _, rel := range r.inputs {
		f, err := r.s.q.LatestFileContent(ctx, query.LatestFileContentParams{ConversationID: r.info.ConversationID, Path: rel})
		if err != nil {
			continue
		}
		if err := sbx.WriteFile(ctx, workspace+"/"+rel, f); err != nil {
			return err
		}
	}
	return nil
}

// Finish ends the run's use of the sandbox. On success it keeps every new or changed file in outputs/ and returns
// the files to deliver: those presented, or, when the model presented none, everything new or changed.
func (r *Run) Finish(ctx context.Context, ok bool) []File {
	r.mu.Lock()
	sbx, presented := r.sbx, r.presented
	r.mu.Unlock()
	if sbx == nil || !ok {
		return nil
	}
	_ = r.s.q.TouchSandbox(ctx, r.info.ConversationID)
	entries, err := sbx.List(ctx, outputsDir, 6)
	if err != nil {
		slog.Warn("list outputs", "conversation", r.info.ConversationID, "err", err)
		return presented
	}
	done := map[string]bool{}
	for _, f := range presented {
		done[f.ID] = true
	}
	var changed []File
	for _, e := range entries {
		if e.Dir || e.Size > maxFile || strings.HasPrefix(e.Name, ".") {
			continue
		}
		rel := strings.TrimPrefix(e.Path, workspace+"/")
		if latest, err := r.s.q.LatestFile(ctx, query.LatestFileParams{ConversationID: r.info.ConversationID, Path: rel}); err == nil &&
			latest.Size == e.Size && !e.Modified.After(latest.CreatedAt) {
			continue
		}
		f, isNew, err := r.keep(ctx, sbx, e.Path, false)
		if err != nil {
			slog.Warn("keep output", "path", e.Path, "err", err)
			continue
		}
		// Only files that may still be delivered are held with their content.
		if isNew && !done[f.ID] && len(presented) == 0 && len(changed) < maxDelivered {
			changed = append(changed, f)
		}
	}
	if len(presented) > 0 || len(changed) == 0 {
		return presented
	}
	// The model made files but presented none: deliver them anyway, so a Feishu user gets them.
	changed = changed[:min(len(changed), maxDelivered)]
	for _, f := range changed {
		_ = r.s.q.MarkFileDelivered(ctx, f.ID)
	}
	return changed
}

// keep stores a sandbox file in the library unless its newest version has the same content. isNew reports
// whether a version was added.
func (r *Run) keep(ctx context.Context, sbx *Sandbox, full string, delivered bool) (File, bool, error) {
	data, err := sbx.ReadFile(ctx, full, maxFile)
	if err != nil {
		return File{}, false, err
	}
	rel := strings.TrimPrefix(full, workspace+"/")
	name := path.Base(full)
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	f := File{Name: name, MimeType: mimeOf(name), Size: int64(len(data)), Data: data}
	if latest, err := r.s.q.LatestFile(ctx, query.LatestFileParams{ConversationID: r.info.ConversationID, Path: rel}); err == nil && latest.Sha256 == hash {
		f.ID, f.Version = latest.ID, int(latest.Version)
		if delivered && !latest.Delivered {
			_ = r.s.q.MarkFileDelivered(ctx, latest.ID)
		}
		return f, false, nil
	}
	row, err := r.s.insertFile(ctx, query.InsertFileParams{TenantID: r.info.TenantID, ConversationID: r.info.ConversationID,
		RunID: nilIfEmpty(r.info.RunID), UserID: nilIfEmpty(r.info.UserID), Source: "output", Path: rel, Name: name,
		MimeType: f.MimeType, Size: f.Size, Sha256: hash, Delivered: delivered, Content: data})
	if err != nil {
		return File{}, false, err
	}
	f.ID, f.Version = row.ID, int(row.Version)
	return f, true, nil
}

// resolve turns a path the model gave into an absolute one inside the sandbox.
func resolve(p string) string {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") {
		p = workspace + "/" + p
	}
	return path.Clean(p)
}

func safeName(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = "file"
	}
	return name
}

var mimeTypes = map[string]string{
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint", ".doc": "application/msword", ".xls": "application/vnd.ms-excel",
	".pdf": "application/pdf", ".csv": "text/csv", ".md": "text/markdown", ".txt": "text/plain", ".json": "application/json",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml",
	".zip": "application/zip", ".html": "text/html",
}

func mimeOf(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if t, ok := mimeTypes[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func sizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// watchOutputs tells OnOutputs what outputs/ holds when it changed since last time.
func (r *Run) watchOutputs(ctx context.Context) {
	if r.info.OnOutputs == nil {
		return
	}
	r.mu.Lock()
	sbx := r.sbx
	r.mu.Unlock()
	if sbx == nil {
		return
	}
	entries, err := sbx.List(ctx, outputsDir, 6)
	if err != nil {
		return
	}
	list := []LiveOutput{}
	var sig strings.Builder
	for _, e := range entries {
		if e.Dir || strings.HasPrefix(e.Name, ".") {
			continue
		}
		rel := strings.TrimPrefix(e.Path, workspace+"/")
		list = append(list, LiveOutput{Path: rel, Name: e.Name, Size: e.Size, Modified: e.Modified})
		fmt.Fprintf(&sig, "%s|%d|%d;", rel, e.Size, e.Modified.UnixNano())
	}
	r.mu.Lock()
	changed := sig.String() != r.outputsSig
	r.outputsSig = sig.String()
	r.mu.Unlock()
	if changed {
		r.info.OnOutputs(list)
	}
}
