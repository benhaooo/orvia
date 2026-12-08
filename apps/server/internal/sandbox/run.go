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
	workspace    = "/workspace"
	inputsDir    = workspace + "/inputs"
	outputsDir   = workspace + "/outputs"
	skillsDir    = "/skills"
	maxFile      = 50 << 20
	maxDelivered = 10
	waitForRoom  = 5 * time.Minute
)

type RunInfo struct {
	TenantID       string
	ConversationID string
	RunID          string
	UserID         string
	Vision         bool
	SaveToDrive    func(ctx context.Context, name string, data []byte) (string, error)
	OnOutputs      func([]LiveOutput)
}

type LiveOutput struct {
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

type File struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Size     int64  `json:"size"`
	Version  int    `json:"version"`
	Data     []byte `json:"-"`
}

// Run 管理单次对话运行对会话沙箱的使用；沙箱延迟到首次工具调用时才真正打开。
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

// ForRun 在智能体开启了电脑能力且租户沙箱配置就绪时，准备本次运行的工具集与提示词。
// allowed 为智能体可用的技能名列表（nil 表示可用全部已启用技能）；comp 为智能体自身的规格与网络覆盖配置。
func (s *Service) ForRun(ctx context.Context, info RunInfo, enabled bool, allowed []string, comp Computer) *Run {
	r := &Run{s: s, info: info}
	if !enabled {
		return r
	}
	st, err := s.Settings(ctx, info.TenantID)
	if err != nil || !st.Ready() {
		return r
	}
	m := st.machine(comp)
	st.Template, st.Network, st.AllowDomains = m.Template, m.Network, m.AllowDomains
	r.st = st
	r.skills = s.runSkills(ctx, info.TenantID, allowed)
	r.Tools = r.tools()
	r.Prompt = prompt(st, info.Vision, r.skills)
	return r
}

func (r *Run) Active() bool { return len(r.Tools) > 0 }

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

func (r *Run) open(ctx context.Context) (*Sandbox, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sbx != nil {
		// 每次 Connect 都会重置沙箱空闲倒计时，因此在长任务期间提前续约，防止运行中途被自动暂停。
		if time.Since(r.lastConnect) < min(2*time.Minute, r.st.idle()/2) {
			return r.sbx, nil
		}
		sbx, err := r.st.client().Connect(ctx, r.sbx.ID, r.st.idle())
		switch {
		case err == nil:
			// 同步刷新数据库里的 last_used_at，运行中计数和后台清理都以此为准。
			_ = r.s.q.TouchSandbox(ctx, r.info.ConversationID)
			r.sbx, r.lastConnect = sbx, time.Now()
			return r.sbx, nil
		case errors.Is(err, ErrGone):
			// 沙箱在此期间已被销毁（管理员手动操作或服务端回收），下面重新创建一个。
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
	// sandbox_id 为空的记录只是之前某次创建中途崩溃留下的占位行，没有实际沙箱可恢复。
	live := err == nil && row.KilledAt == nil && row.SandboxID != ""
	if live && (row.Template != want.Template || row.Network != want.key()) {
		// 现有沙箱的规格或网络策略与当前要求不一致（例如配置被修改、群聊切换了智能体，或历史记录尚未记录该字段）：
		// 销毁旧沙箱并重建，原会话文件会在 prepare 阶段恢复进去。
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
		// 新建沙箱若初始化失败则直接丢弃，确保下次重试时从头创建并完整恢复文件。
		if fresh {
			r.discard(ctx, c, sbx.ID, true)
		}
		return nil, friendly(err)
	}
	r.sbx, r.lastConnect = sbx, time.Now()
	return sbx, nil
}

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

// seat 代表租户并发运行上限中的一个名额占位。会话沙箱通过 sandboxes 表行占位：新建时先写入无 sandbox_id 的占位行（create != nil），
// 恢复暂停沙箱时刷新 last_used_at；不属于任何会话的预览任务则写入 sandbox_ephemeral 表，有效期为 ephemeral。
type seat struct {
	tenantID       string
	conversationID string
	create         *machine
	lastUsed       time.Time
	ephemeral      time.Duration

	ephemeralID string
}

// withRoom 先抢占名额（名额满或服务端资源不足时最多等待重试 waitForRoom），随后在锁外执行 start。
// 若 start 失败会归还名额；预览任务的名额在结束后通过 release 主动释放。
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

// claim 在持有租户级 advisory lock 的单个事务内统计占用并抢占名额，确保跨进程并发启动的对话和预览不会超卖名额。
// 锁仅覆盖这两条数据库语句，实际创建沙箱在释放锁后进行。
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

func (s *Service) release(ctx context.Context, seat *seat) error {
	if seat.ephemeralID == "" {
		return nil
	}
	return s.q.ReleaseEphemeral(context.WithoutCancel(ctx), seat.ephemeralID)
}

// prepare 每次都会重新写入技能目录（确保跟随服务发布更新）；对于新建沙箱，还会恢复会话历史附件与最新产出文件，
// 对于恢复的沙箱则只同步本轮新传入的附件。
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

// Finish 在本次运行结束时收尾：成功时把 outputs/ 中新增或修改的文件落库保存，并返回待交付的文件列表
// （优先返回模型显式调用 present_files 交付的文件；若模型未交付任何文件，则自动交付所有新增或修改的文件）。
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
		// 只为仍有可能自动交付的文件保留内存中的文件内容，避免无谓占用内存。
		if isNew && !done[f.ID] && len(presented) == 0 && len(changed) < maxDelivered {
			changed = append(changed, f)
		}
	}
	if len(presented) > 0 || len(changed) == 0 {
		return presented
	}
	// 模型生成了文件但忘记调用 present_files 时仍自动标记交付，保证飞书等渠道的用户能收到文件。
	changed = changed[:min(len(changed), maxDelivered)]
	for _, f := range changed {
		_ = r.s.q.MarkFileDelivered(ctx, f.ID)
	}
	return changed
}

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
