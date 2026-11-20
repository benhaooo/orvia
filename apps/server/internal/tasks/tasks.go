// Package tasks is scheduled tasks: a prompt that runs on a schedule as its creator (with their permissions) and
// sends the result to Feishu. Each task carries its next run time; a once-a-minute tick (on one node) starts the
// ones that are due.
package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/robfig/cron/v3"

	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/queue"
)

const (
	minInterval     = 30 * time.Minute
	maxTasksPerUser = 20
	DefaultTimezone = "Asia/Shanghai"
)

// Target is where a task's result is delivered.
type Target struct {
	// feishu_user | feishu_chat
	Type  string `json:"type"`
	AppID string `json:"appId"`
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Label is how the target reads in a sentence.
func (t Target) Describe() string {
	if t.Type == "feishu_chat" {
		return "群「" + t.Label + "」"
	}
	return t.Label + "（私聊）"
}

// Task is a scheduled task with its target decoded.
type Task struct {
	query.ScheduledTask
	Target Target
}

func taskOf(row query.ScheduledTask) *Task {
	t := &Task{ScheduledTask: row}
	_ = json.Unmarshal(row.Target, &t.Target)
	return t
}

func tasksOf(rows []query.ScheduledTask) []*Task {
	out := make([]*Task, len(rows))
	for i, r := range rows {
		out[i] = taskOf(r)
	}
	return out
}

type Service struct {
	pool  *db.Pool
	q     *query.Queries
	Queue queue.Enqueuer
}

func New(pool *db.Pool) *Service { return &Service{pool: pool, q: query.New(pool)} }

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func schedule(expr string) (cron.Schedule, error) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return nil, fmt.Errorf("need 5 fields")
	}
	// Sunday may be written 7.
	dow := strings.Split(f[4], ",")
	for i, d := range dow {
		if d == "7" {
			dow[i] = "0"
		}
	}
	f[4] = strings.Join(dow, ",")
	return parser.Parse(strings.Join(f, " "))
}

func location(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}

// next is the first run time after t, or zero.
func next(expr, tz string, after time.Time) time.Time {
	s, err := schedule(expr)
	if err != nil {
		return time.Time{}
	}
	return s.Next(after.In(location(tz)))
}

// Validate returns an error meant for the user/model if the schedule is invalid or too frequent, else the next
// three run times.
func Validate(expr string) ([]time.Time, error) {
	if len(strings.Fields(expr)) != 5 {
		return nil, fmt.Errorf("时间表需要是 5 段的 cron 表达式，例如「0 9 * * 1-5」表示工作日早上 9 点")
	}
	s, err := schedule(expr)
	if err != nil {
		return nil, fmt.Errorf("看不懂这个时间表：%s", expr)
	}
	t := time.Now().In(location(DefaultTimezone))
	times := make([]time.Time, 4)
	for i := range times {
		t = s.Next(t)
		if t.IsZero() {
			return nil, fmt.Errorf("看不懂这个时间表：%s", expr)
		}
		times[i] = t
	}
	for i := 1; i < len(times); i++ {
		if times[i].Sub(times[i-1]) < minInterval {
			return nil, fmt.Errorf("定时任务最频繁每 %d 分钟运行一次", int(minInterval.Minutes()))
		}
	}
	return times[:3], nil
}

// NextRun is when an enabled task runs next, or nil.
func NextRun(t *Task) *time.Time {
	if !t.Enabled {
		return nil
	}
	n := next(t.Cron, t.Timezone, time.Now())
	if n.IsZero() {
		return nil
	}
	return &n
}

// CreateInput is a new task.
type CreateInput struct {
	TenantID, UserID, AgentID, Name, Prompt, Cron string
	Target                                        Target
}

func (s *Service) Create(ctx context.Context, in CreateInput) (*Task, error) {
	if _, err := Validate(in.Cron); err != nil {
		return nil, err
	}
	count, err := s.q.CountUserTasks(ctx, in.UserID)
	if err != nil {
		return nil, err
	}
	if count >= maxTasksPerUser {
		return nil, fmt.Errorf("每人最多 %d 个定时任务，请先删掉不用的", maxTasksPerUser)
	}
	target, _ := json.Marshal(in.Target)
	nextRun := next(in.Cron, DefaultTimezone, time.Now())
	var t *Task
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		conv, err := q.CreateConversation(ctx, query.CreateConversationParams{TenantID: in.TenantID, AgentID: in.AgentID, Kind: "scheduled",
			UserID: &in.UserID, Title: &in.Name})
		if err != nil {
			return err
		}
		row, err := q.CreateTask(ctx, query.CreateTaskParams{TenantID: in.TenantID, UserID: in.UserID, AgentID: in.AgentID, Name: in.Name,
			Prompt: in.Prompt, Cron: in.Cron, Timezone: DefaultTimezone, Target: target, ConversationID: &conv.ID, NextRunAt: &nextRun})
		t = taskOf(row)
		return err
	})
	if err != nil {
		return nil, err
	}
	slog.Info("task created", "task", t.ID, "name", t.Name, "by", in.UserID, "cron", t.Cron)
	return t, nil
}

// List is a user's tasks, newest first.
func (s *Service) List(ctx context.Context, userID string) ([]*Task, error) {
	rows, err := s.q.UserTasks(ctx, userID)
	return tasksOf(rows), err
}

// ListTenant is every task of a tenant with its owner's name, for admins.
func (s *Service) ListTenant(ctx context.Context, tenantID string) ([]*Task, []string, error) {
	rows, err := s.q.TenantTasks(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	tasks := make([]*Task, len(rows))
	owners := make([]string, len(rows))
	for i, r := range rows {
		tasks[i], owners[i] = taskOf(r.ScheduledTask), r.OwnerName
	}
	return tasks, owners, nil
}

// Get is a task the user owns (or any task of the tenant, for admins), or nil.
func (s *Service) Get(ctx context.Context, id, userID, tenantID string, admin bool) (*Task, error) {
	row, err := s.q.TenantTask(ctx, query.TenantTaskParams{ID: id, TenantID: tenantID})
	if db.NoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !admin && row.UserID != userID {
		return nil, nil
	}
	return taskOf(row), nil
}

// ByID is a task, deleted or not.
func (s *Service) ByID(ctx context.Context, id string) (*Task, error) {
	row, err := s.q.TaskByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return taskOf(row), nil
}

// SetEnabled pauses or resumes a task. Resuming schedules from now: missed runs are not made up.
func (s *Service) SetEnabled(ctx context.Context, t *Task, enabled bool) error {
	n := next(t.Cron, t.Timezone, time.Now())
	return s.q.SetTaskEnabled(ctx, query.SetTaskEnabledParams{ID: t.ID, Enabled: enabled, NextRunAt: &n})
}

// Remove hides a task (kept for audit).
func (s *Service) Remove(ctx context.Context, t *Task) error {
	return s.q.DeleteTask(ctx, t.ID)
}

// RunNow starts a run outside the schedule.
func (s *Service) RunNow(ctx context.Context, t *Task) error {
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := s.startRun(ctx, tx, t)
		return err
	})
}

// startRun records a run in the task's conversation and queues it.
func (s *Service) startRun(ctx context.Context, tx pgx.Tx, t *Task) (string, error) {
	if t.ConversationID == nil {
		return "", fmt.Errorf("task %s has no conversation", t.ID)
	}
	source, _ := json.Marshal(map[string]string{"type": "scheduled", "taskId": t.ID})
	runID, err := query.New(tx).InsertRun(ctx, query.InsertRunParams{TenantID: t.TenantID, ConversationID: *t.ConversationID, AgentID: t.AgentID,
		UserID: &t.UserID, Prompt: t.Prompt, Source: source})
	if err != nil {
		return "", err
	}
	return runID, s.Queue.EnqueueRun(ctx, tx, runID)
}

// RecordResult notes how the last run went.
func (s *Service) RecordResult(ctx context.Context, taskID string, ok bool) error {
	status := "failed"
	if ok {
		status = "succeeded"
	}
	return s.q.RecordTaskResult(ctx, query.RecordTaskResultParams{ID: taskID, LastStatus: &status})
}

// Tick starts every task that is due, each in its own transaction with its next run time moved on. A task missed
// while the service was down runs once, not once per missed time.
func (s *Service) Tick(ctx context.Context) error {
	for {
		started := false
		err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
			q := query.New(tx)
			row, err := q.NextDueTask(ctx)
			if db.NoRows(err) {
				return nil
			}
			if err != nil {
				return err
			}
			started = true
			t := taskOf(row)
			n := next(t.Cron, t.Timezone, time.Now())
			if err := q.SetTaskNextRun(ctx, query.SetTaskNextRunParams{ID: t.ID, NextRunAt: &n}); err != nil {
				return err
			}
			runID, err := s.startRun(ctx, tx, t)
			if err == nil {
				slog.Info("task due", "task", t.ID, "name", t.Name, "run", runID)
			}
			return err
		})
		if err != nil || !started {
			return err
		}
	}
}

// Backfill gives tasks created before next_run_at existed their next run time.
func (s *Service) Backfill(ctx context.Context) error {
	rows, err := s.q.TasksWithoutNextRun(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if n := next(r.Cron, r.Timezone, time.Now()); !n.IsZero() {
			if err := s.q.SetTaskNextRun(ctx, query.SetTaskNextRunParams{ID: r.ID, NextRunAt: &n}); err != nil {
				return err
			}
		}
	}
	return nil
}

// View is a task as the API returns it: with a readable schedule and the next run time.
type View struct {
	ID             string      `json:"id"`
	Name           string      `json:"name"`
	Prompt         string      `json:"prompt"`
	Cron           string      `json:"cron"`
	Schedule       string      `json:"schedule"`
	Target         Target      `json:"target"`
	Enabled        bool        `json:"enabled"`
	NextRunAt      *httpx.Time `json:"nextRunAt"`
	LastRunAt      *httpx.Time `json:"lastRunAt"`
	LastStatus     *string     `json:"lastStatus"`
	ConversationID *string     `json:"conversationId"`
	CreatedAt      httpx.Time  `json:"createdAt"`
	OwnerName      string      `json:"ownerName,omitempty"`
}

func ViewOf(t *Task, owner string) View {
	return View{ID: t.ID, Name: t.Name, Prompt: t.Prompt, Cron: t.Cron, Schedule: DescribeCron(t.Cron), Target: t.Target, Enabled: t.Enabled,
		NextRunAt: httpx.TimePtr(NextRun(t)), LastRunAt: httpx.TimePtr(t.LastRunAt), LastStatus: t.LastStatus, ConversationID: t.ConversationID,
		CreatedAt: httpx.Time{Time: t.CreatedAt}, OwnerName: owner}
}

var (
	digits    = regexp.MustCompile(`^\d+$`)
	hourList  = regexp.MustCompile(`^\d+(,\d+)+$`)
	everyHour = regexp.MustCompile(`^\*/(\d+)$`)
	dowList   = regexp.MustCompile(`^[0-7](,[0-7])*$`)
)

// DescribeCron reads a schedule in words: "0 9 * * 1-5" → "工作日 09:00". Shapes it doesn't know stay as written.
func DescribeCron(expr string) string {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return expr
	}
	m, h, dom, mon, dow := f[0], f[1], f[2], f[3], f[4]
	if !digits.MatchString(m) || mon != "*" {
		return expr
	}
	names := []string{"日", "一", "二", "三", "四", "五", "六", "日"}
	pad := func(s string) string {
		if len(s) < 2 {
			return "0" + s
		}
		return s
	}
	minute := pad(m)
	mi, _ := strconv.Atoi(m)
	if h == "*" && dom == "*" && dow == "*" {
		return fmt.Sprintf("每小时第 %d 分", mi)
	}
	if hourList.MatchString(h) && dom == "*" && dow == "*" {
		var parts []string
		for _, x := range strings.Split(h, ",") {
			parts = append(parts, pad(x)+":"+minute)
		}
		return "每天 " + strings.Join(parts, "、")
	}
	if !digits.MatchString(h) {
		if e := everyHour.FindStringSubmatch(h); e != nil && dom == "*" && dow == "*" {
			return fmt.Sprintf("每 %s 小时（第 %d 分）", e[1], mi)
		}
		return expr
	}
	at := pad(h) + ":" + minute
	switch {
	case dom == "*" && dow == "*":
		return "每天 " + at
	case dom == "*" && (dow == "1-5" || dow == "MON-FRI"):
		return "工作日 " + at
	case dom == "*" && dowList.MatchString(dow):
		var ds []string
		for _, d := range strings.Split(dow, ",") {
			n, _ := strconv.Atoi(d)
			ds = append(ds, names[n])
		}
		return "每周" + strings.Join(ds, "、") + " " + at
	case digits.MatchString(dom) && dow == "*":
		return "每月 " + dom + " 日 " + at
	}
	return expr
}
