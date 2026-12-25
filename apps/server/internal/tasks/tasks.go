package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/robfig/cron/v3"

	"orvia/internal/chat"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/queue"
	"orvia/internal/timeline"
)

const (
	minInterval     = 30 * time.Minute
	maxTasksPerUser = 20
	DefaultTimezone = "Asia/Shanghai"
)

// DeliverTo 是结果发到哪，对应 scheduled_tasks.deliver_to。结果总会留在任务的会话里，这里说的是另外发到哪。
type DeliverTo string

const (
	// DeliverWeb 表示不另外发送，结果只留在网页。
	DeliverWeb DeliverTo = "web"
	// DeliverDM 发到创建人的飞书私聊。
	DeliverDM DeliverTo = "feishu_dm"
	// DeliverGroup 发到一个飞书群聊。
	DeliverGroup DeliverTo = "feishu_group"
)

type Target struct {
	DeliverTo DeliverTo
	// 只有 DeliverGroup 才有，其他为 nil。
	ChatID, ChatName *string
}

// Describe 接在「结果」后面读，例如：结果发到飞书私聊。
func (t Target) Describe() string {
	switch t.DeliverTo {
	case DeliverDM:
		return "发到飞书私聊"
	case DeliverGroup:
		return "发到飞书群「" + *t.ChatName + "」"
	default:
		return "只留在网页"
	}
}

type Task struct {
	query.ScheduledTask
	Target Target
	// 只有 List、ListAll 和 OfConversation 会读取。
	OwnerName string
	// 只有 List 和 ListAll 会读取；还没运行过时为 nil。
	LastRun *LastRun
}

// LastRun 是任务最近一次运行。
type LastRun struct {
	Status chat.RunStatus `json:"status"`
	At     httpx.Time     `json:"at"`
	// 结果没能送到飞书的原因。
	DeliveryError *string `json:"deliveryError"`
}

func taskOf(row query.ScheduledTask) *Task {
	return &Task{ScheduledTask: row, Target: Target{DeliverTo: DeliverTo(row.DeliverTo), ChatID: row.ChatID, ChatName: row.ChatName}}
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
		return nil, errors.New("need 5 fields")
	}
	// 兼容将周日写作 7 的 cron 写法，统一转为 0。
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

func next(expr, tz string, after time.Time) time.Time {
	s, err := schedule(expr)
	if err != nil {
		return time.Time{}
	}
	return s.Next(after.In(location(tz)))
}

func Validate(expr string) ([]time.Time, error) {
	if len(strings.Fields(expr)) != 5 {
		return nil, errors.New("时间表需要是 5 段的 cron 表达式，例如「0 9 * * 1-5」表示工作日早上 9 点")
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

type CreateInput struct {
	UserID, AgentID, Name, Prompt, Cron string
	Target                              Target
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
	nextRun := next(in.Cron, DefaultTimezone, time.Now())
	var t *Task
	err = db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		q := query.New(tx)
		conv, err := q.CreateConversation(ctx, query.CreateConversationParams{
			AgentID: in.AgentID, Kind: string(chat.KindScheduled),
			UserID: &in.UserID, Title: &in.Name,
		})
		if err != nil {
			return err
		}
		row, err := q.CreateTask(ctx, query.CreateTaskParams{
			UserID: in.UserID, AgentID: in.AgentID, Name: in.Name,
			Prompt: in.Prompt, Cron: in.Cron, Timezone: DefaultTimezone,
			DeliverTo: string(in.Target.DeliverTo), ChatID: in.Target.ChatID, ChatName: in.Target.ChatName, ConversationID: conv.ID, NextRunAt: nextRun,
		})
		t = taskOf(row)
		return err
	})
	if err != nil {
		return nil, err
	}
	slog.Info("task created", "task", t.ID, "name", t.Name, "by", in.UserID, "cron", t.Cron)
	return t, nil
}

// List 列出一名成员的任务。
func (s *Service) List(ctx context.Context, userID string) ([]*Task, error) {
	return s.list(ctx, &userID)
}

// ListAll 列出所有成员的任务。
func (s *Service) ListAll(ctx context.Context) ([]*Task, error) { return s.list(ctx, nil) }

func (s *Service) list(ctx context.Context, userID *string) ([]*Task, error) {
	rows, err := s.q.Tasks(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]*Task, len(rows))
	for i, r := range rows {
		t := taskOf(r.ScheduledTask)
		t.OwnerName = r.OwnerName
		if r.Status != nil {
			t.LastRun = &LastRun{Status: chat.RunStatus(*r.Status), At: httpx.Time{Time: *r.StartedAt}, DeliveryError: r.DeliveryError}
		}
		out[i] = t
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, id, userID string, admin bool) (*Task, error) {
	row, err := s.q.ActiveTask(ctx, id)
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

// OfConversation 返回会话所属的任务，包括已经删除的。
func (s *Service) OfConversation(ctx context.Context, conversationID string) (*Task, error) {
	row, err := s.q.TaskOfConversation(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	t := taskOf(row.ScheduledTask)
	t.OwnerName = row.OwnerName
	return t, nil
}

// 暂停或恢复定时任务；恢复时从当前时间重新计算下次执行时间，不补跑停用期间错过的次数。
func (s *Service) SetEnabled(ctx context.Context, t *Task, enabled bool) error {
	n := next(t.Cron, t.Timezone, time.Now())
	return s.q.SetTaskEnabled(ctx, query.SetTaskEnabledParams{ID: t.ID, Enabled: enabled, NextRunAt: n})
}

// 软删除任务以隐藏展示，保留历史记录用于审计。
func (s *Service) Remove(ctx context.Context, t *Task) error {
	return s.q.DeleteTask(ctx, t.ID)
}

func (s *Service) RunNow(ctx context.Context, t *Task) error {
	return db.Tx(ctx, s.pool, func(tx pgx.Tx) error { return s.trigger(ctx, tx, t) })
}

// trigger 替创建人在任务的会话里写一条消息，内容是任务说明，由 worker 处理。
func (s *Service) trigger(ctx context.Context, tx pgx.Tx, t *Task) error {
	q := query.New(tx)
	name, err := q.ActiveMemberName(ctx, t.UserID)
	if err != nil {
		return err
	}
	m, err := q.AddUserMessage(ctx, query.AddUserMessageParams{
		ConversationID: t.ConversationID, UserID: t.UserID, UserName: name,
		Text: t.Prompt, Via: string(chat.ViaSchedule), Status: string(chat.MessagePending),
	})
	if err != nil {
		return err
	}
	if err := timeline.EmitUser(ctx, tx, m, false); err != nil {
		return err
	}
	return s.Queue.EnqueueMessages(ctx, tx, t.ConversationID)
}

// 逐个在独立事务中触发所有到期任务并推进其下次运行时间；服务停机期间错过的调度周期只补执行一次，不会按错过次数重复补跑。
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
			if err := q.SetTaskNextRun(ctx, query.SetTaskNextRunParams{ID: t.ID, NextRunAt: n}); err != nil {
				return err
			}
			slog.Info("task due", "task", t.ID, "name", t.Name)
			return s.trigger(ctx, tx, t)
		})
		if err != nil || !started {
			return err
		}
	}
}

type View struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Prompt    string    `json:"prompt"`
	Cron      string    `json:"cron"`
	Schedule  string    `json:"schedule"`
	DeliverTo DeliverTo `json:"deliverTo"`
	// 只有发到飞书群聊时才有。
	ChatName       *string     `json:"chatName"`
	Enabled        bool        `json:"enabled"`
	NextRunAt      *httpx.Time `json:"nextRunAt"`
	LastRun        *LastRun    `json:"lastRun"`
	ConversationID string      `json:"conversationId"`
	CreatedAt      httpx.Time  `json:"createdAt"`
	OwnerName      string      `json:"ownerName"`
}

func views(list []*Task) []View {
	out := make([]View, len(list))
	for i, t := range list {
		out[i] = View{
			ID: t.ID, Name: t.Name, Prompt: t.Prompt, Cron: t.Cron, Schedule: DescribeCron(t.Cron), DeliverTo: t.Target.DeliverTo, ChatName: t.ChatName,
			Enabled: t.Enabled, NextRunAt: httpx.TimePtr(NextRun(t)), LastRun: t.LastRun, ConversationID: t.ConversationID,
			CreatedAt: httpx.Time{Time: t.CreatedAt}, OwnerName: t.OwnerName,
		}
	}
	return out
}
