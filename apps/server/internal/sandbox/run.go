package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"sync"
	"time"

	"orvia/internal/agent"
	"orvia/internal/files"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/skills"
)

const (
	workspace    = "/workspace"
	inputsDir    = workspace + "/inputs"
	outputsDir   = workspace + "/outputs"
	skillsDir    = "/skills"
	maxDelivered = 10
	waitForRoom  = 5 * time.Minute
)

type RunInfo struct {
	ConversationID string
	RunID          string
	UserID         string
	Vision         bool
	OnOutputs      func([]LiveOutput)
}

type LiveOutput struct {
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// Run 管理单次对话运行对会话沙箱的使用；沙箱延迟到首次工具调用时才真正打开。
type Run struct {
	Tools  []*agent.Tool
	Prompt string

	s      *Service
	st     Settings
	info   RunInfo
	skills []skills.Usable

	mu          sync.Mutex
	sbx         *Sandbox
	lastConnect time.Time
	inputs      []string
	presented   []files.File
	outputsSig  string
}

// ForRun 在智能体开启了电脑能力且沙箱配置就绪时，准备本次运行的工具集与提示词。
// agentSkills 是 agents.skills 的原值；comp 为智能体自身的规格与网络覆盖配置。
func (s *Service) ForRun(ctx context.Context, info RunInfo, enabled bool, agentSkills json.RawMessage, comp Computer) *Run {
	r := &Run{s: s, info: info}
	if !enabled {
		return r
	}
	st, err := s.Settings(ctx)
	if err != nil || !st.Ready() {
		return r
	}
	m := st.machine(comp)
	st.Template, st.Network, st.AllowDomains = m.Template, m.Network, m.AllowDomains
	r.st = st
	if r.skills, err = s.Skills.ForAgent(ctx, agentSkills); err != nil {
		slog.Warn("skills for run", "err", err)
	}
	r.Tools = r.tools()
	r.Prompt = prompt(st, info.Vision, r.skills)
	return r
}

func (r *Run) Active() bool { return len(r.Tools) > 0 }

// SaveInput 把附件存进文件库。
func (r *Run) SaveInput(ctx context.Context, name string, data []byte) (files.File, error) {
	return r.s.Files.SaveInput(ctx, r.scope(), name, data)
}

// UseInput 把文件库里的一个附件放进沙箱，返回它在沙箱里的路径。沙箱还没打开时，等打开时再放。
func (r *Run) UseInput(ctx context.Context, fileID string) (string, error) {
	rows, err := r.s.Files.Inputs(ctx, r.info.ConversationID, []string{fileID})
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", errors.New("文件已过期删除")
	}
	rel := rows[0].Path
	full := workspace + "/" + rel
	r.mu.Lock()
	r.inputs = append(r.inputs, rel)
	sbx := r.sbx
	r.mu.Unlock()
	if sbx == nil {
		return full, nil
	}
	data, err := r.s.Files.LatestContent(ctx, r.info.ConversationID, rel)
	if err == nil {
		err = sbx.WriteFile(ctx, full, data)
	}
	if err != nil {
		return "", friendly(err)
	}
	return full, nil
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
		seat := &seat{conversationID: r.info.ConversationID, lastUsed: row.LastUsedAt}
		sbx, err = r.s.withRoom(ctx, seat, waitForRoom, func() (*Sandbox, error) { return c.Connect(ctx, row.SandboxID, r.st.idle()) })
		if errors.Is(err, ErrGone) {
			sbx = nil
		} else if err != nil {
			return nil, friendly(err)
		}
	}
	if sbx == nil {
		seat := &seat{conversationID: r.info.ConversationID, create: &want}
		sbx, err = r.s.withRoom(ctx, seat, waitForRoom, func() (*Sandbox, error) {
			return c.Create(ctx, CreateOptions{
				Template: r.st.Template, Idle: r.st.idle(), Network: r.st.Network,
				AllowDomains: r.st.AllowDomains, Metadata: map[string]string{"app": "orvia", "conversationId": r.info.ConversationID},
			})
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
		saved, err := r.s.Files.LatestAll(ctx, r.info.ConversationID)
		if err != nil {
			return err
		}
		for _, f := range saved {
			if err := sbx.WriteFile(ctx, workspace+"/"+f.Path, f.Content); err != nil {
				return err
			}
			_ = r.s.Files.Touch(ctx, f.ID)
		}
		return nil
	}
	for _, rel := range r.inputs {
		f, err := r.s.Files.LatestContent(ctx, r.info.ConversationID, rel)
		if err != nil {
			continue
		}
		if err := sbx.WriteFile(ctx, workspace+"/"+rel, f); err != nil {
			return err
		}
	}
	return nil
}

// Finish 在本次运行结束时收尾：把 outputs/ 中新增或修改的文件落库（沙箱重建后靠它恢复文件），返回模型用 present_files 交付的文件。
// 运行失败或被中止时同样处理：模型交付过的文件照发。
func (r *Run) Finish(ctx context.Context) []files.File {
	r.mu.Lock()
	sbx, presented := r.sbx, r.presented
	r.mu.Unlock()
	if sbx == nil {
		return nil
	}
	_ = r.s.q.TouchSandbox(ctx, r.info.ConversationID)
	entries, err := sbx.List(ctx, outputsDir, 6)
	if err != nil {
		slog.Warn("list outputs", "conversation", r.info.ConversationID, "err", err)
		return presented
	}
	for _, e := range entries {
		if e.Dir || e.Size > files.MaxSize || strings.HasPrefix(e.Name, ".") {
			continue
		}
		rel := strings.TrimPrefix(e.Path, workspace+"/")
		if latest, err := r.s.Files.Latest(ctx, r.info.ConversationID, rel); err == nil &&
			latest.Size == e.Size && !e.Modified.After(latest.CreatedAt) {
			continue
		}
		if _, err := r.keep(ctx, sbx, e.Path, false); err != nil {
			slog.Warn("keep output", "path", e.Path, "err", err)
		}
	}
	return presented
}

// ReadOutput 读取一个成品，同时存进文件库。
func (r *Run) ReadOutput(ctx context.Context, raw string) (name string, data []byte, err error) {
	sbx, err := r.open(ctx)
	if err != nil {
		return "", nil, err
	}
	f, err := r.output(ctx, sbx, raw, false)
	return f.Name, f.Data, err
}

// output 把模型给的路径 raw 上的成品存进文件库；不在 outputs/ 里或不存在时，返回给模型看的说明。
func (r *Run) output(ctx context.Context, sbx *Sandbox, raw string, delivered bool) (files.File, error) {
	full := resolve(raw)
	if !strings.HasPrefix(full, outputsDir+"/") {
		return files.File{}, fmt.Errorf("%s 不在 %s/ 里：先把文件放进 outputs/", full, outputsDir)
	}
	f, err := r.keep(ctx, sbx, full, delivered)
	if NotFound(err) {
		return files.File{}, fmt.Errorf("%s 不存在", full)
	}
	if err != nil {
		return files.File{}, friendly(err)
	}
	return f, nil
}

func (r *Run) keep(ctx context.Context, sbx *Sandbox, full string, delivered bool) (files.File, error) {
	data, err := sbx.ReadFile(ctx, full, files.MaxSize)
	if err != nil {
		return files.File{}, err
	}
	f, _, err := r.s.Files.SaveOutput(ctx, r.scope(), strings.TrimPrefix(full, workspace+"/"), data, delivered)
	return f, err
}

func (r *Run) scope() files.Scope {
	return files.Scope{ConversationID: r.info.ConversationID, RunID: r.info.RunID, UserID: r.info.UserID}
}

func resolve(p string) string {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") {
		p = workspace + "/" + p
	}
	return path.Clean(p)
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
