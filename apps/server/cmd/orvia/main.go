// orvia 将完整服务端打包为单个可执行程序，通过 ROLE 选择运行角色：gateway（HTTP API、Web 应用与飞书长连接）、
// worker（执行队列任务与定时调度）或 all（同时运行两者，默认值）。
//
//	orvia                           启动服务端
//	orvia dev-session [name] [role] 仅限开发环境：为本地测试用户生成并打印会话 Cookie
//	orvia setup-code                打印创建初始管理员所需的安装口令（仅在尚无管理员时有效）
//	orvia version                   打印版本号
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	// 定时调度与时间戳固定使用 Asia/Shanghai，即使宿主系统缺少时区文件也能正常运行。
	_ "time/tzdata"

	"github.com/riverqueue/river"

	"orvia/internal/access"
	"orvia/internal/admin"
	"orvia/internal/atlas"
	"orvia/internal/auth"
	"orvia/internal/confirmations"
	"orvia/internal/connectors"
	"orvia/internal/conversations"
	"orvia/internal/feishu"
	"orvia/internal/files"
	"orvia/internal/integrations"
	"orvia/internal/models"
	"orvia/internal/persona"
	"orvia/internal/platform/clock"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/db/query"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/runs"
	"orvia/internal/sandbox"
	"orvia/internal/setup"
	"orvia/internal/signin"
	"orvia/internal/skills"
	"orvia/internal/tasks"
	"orvia/internal/timeline"
	"orvia/internal/tools"
	"orvia/web"
)

// version 在构建镜像时写入（-ldflags "-X main.version=…"）。
var version = "dev"

func main() { os.Exit(run()) }

func run() int {
	level := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return 0
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// 收到第一次停止信号后恢复默认处理：等待期间再按一次 Ctrl+C 就立即退出。
	context.AfterFunc(ctx, stop)

	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "":
		err = serve(ctx, cfg)
	case "dev-session":
		err = devSession(ctx, cfg, os.Args[2:])
	case "setup-code":
		fmt.Println(signin.New(nil, crypto.New(cfg.SecretKey), nil, cfg.PublicURL).SetupCode())
	default:
		err = fmt.Errorf("unknown command %q", cmd)
	}
	// 启动途中收到停止信号，不算出错。
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("orvia", "err", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, cfg *config.Config) error {
	if !cfg.FixedDate.IsZero() {
		clock.Fix(cfg.FixedDate)
		slog.Warn("FIXED_DATE is set; the model sees this date instead of today", "date", cfg.FixedDate.Format("2006-01-02"))
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, int32(max(10, cfg.WorkerConcurrency*2+cfg.DeliveryConcurrency+6)))
	if err != nil {
		return err
	}
	defer pool.Close()
	box := crypto.New(cfg.SecretKey)
	if cfg.Gateway {
		err = setup.Prepare(ctx, pool, box)
	} else {
		err = setup.Wait(ctx, pool, box)
	}
	if err != nil {
		return err
	}

	// ctx 在收到停止信号时取消；live 等执行中的 run 收尾后才取消。
	// 两者之间，通知、网页和飞书长连接照常工作，员工仍能确认操作、停止回复。
	live, stopLive := context.WithCancel(context.WithoutCancel(ctx))
	defer stopLive()
	hub := notify.New(pool)
	go hub.Run(live)

	fs := feishu.NewService(pool, box)
	userAuth := feishu.NewUserAuth(pool, box, fs, cfg.PublicURL, func(ctx context.Context) ([]feishu.Scope, error) {
		return tools.FeishuScopes(ctx, query.New(pool))
	})
	confirms := confirmations.New(pool, hub)
	ts := tasks.New(pool)
	cs := connectors.New(pool, box, cfg.PublicURL)
	sbx := sandbox.New(pool, box)
	ms := models.New(pool, box)
	sk := skills.New(pool, ms.Complete)
	fl := files.New(pool, sbx)
	sbx.Files, sbx.Skills = fl, sk

	opts := queue.Options{Concurrency: cfg.WorkerConcurrency, DeliveryConcurrency: cfg.DeliveryConcurrency}
	var worker *runs.Worker
	if cfg.Worker {
		worker = &runs.Worker{Pool: pool, Models: ms, Notify: hub, Feishu: fs, Auth: userAuth, Confirmations: confirms, Tasks: ts, Connectors: cs, Sandbox: sbx}
		workers := river.NewWorkers()
		river.AddWorker(workers, worker)
		river.AddWorker(workers, &runs.FeishuReplyWorker{Feishu: fs, Queries: query.New(pool)})
		river.AddWorker(workers, &runs.TaskResultWorker{Feishu: fs, Queries: query.New(pool), Tasks: ts})
		river.AddWorker(workers, &timeline.CleanupWorker{Queries: query.New(pool)})
		river.AddWorker(workers, &tasks.TickWorker{Tasks: ts})
		river.AddWorker(workers, &connectors.CheckWorker{Connectors: cs})
		river.AddWorker(workers, &sandbox.CleanupWorker{Sandbox: sbx})
		river.AddWorker(workers, &skills.ProfileWorker{Skills: sk})
		river.AddWorker(workers, &skills.ProfileBackfillWorker{Skills: sk})
		river.AddWorker(workers, &files.PreviewWorker{Files: fl})
		river.AddWorker(workers, &conversations.TitleWorker{Pool: pool, Complete: ms.Complete})
		opts.Workers = workers
		opts.Periodic = []*river.PeriodicJob{queue.EveryMinute(), timeline.Hourly(), connectors.Hourly(), sandbox.Every10Minutes()}
	}
	q, err := queue.New(pool, opts)
	if err != nil {
		return err
	}
	ts.Queue = q
	if worker != nil {
		worker.Jobs = q.Client
	}
	sk.Jobs = q.Client
	fl.Jobs = q.Client

	fs.Start(ctx, hub)
	if ctx.Err() != nil {
		return nil
	}

	if worker != nil {
		worker.Listen()
		if err := worker.Recover(ctx); err != nil {
			return err
		}
		// 不跟随停止信号：停止时由 queue.Stop 先等执行中的 run 结束。
		if err := q.Client.Start(context.WithoutCancel(ctx)); err != nil {
			return err
		}
		// 给还没有名片的技能重新投递任务：安装时可能还没有默认模型，或者任务已放弃重试。
		if _, err := q.Client.Insert(ctx, skills.ProfileBackfillArgs{}, nil); err != nil {
			slog.Warn("queue skill profiles", "err", err)
		}
		slog.Info("worker started", "concurrency", cfg.WorkerConcurrency)
	}

	if !cfg.Gateway {
		<-ctx.Done()
		worker.Stopping()
		q.Stop()
		return nil
	}

	saveToFeishu := func(ctx context.Context) (bool, error) {
		return tools.FeishuToolOn(ctx, query.New(pool), tools.SaveToFeishu)
	}
	sessions := auth.New(pool, cfg.PublicURL)
	signIn := signin.New(pool, box, sessions, cfg.PublicURL)
	signIn.Feishu = func() bool { _, err := fs.Current(); return err == nil }
	signIn.SaveToFeishu = saveToFeishu
	signIn.Announce(ctx)
	acc := access.New(pool, fs)
	enq := runs.NewEnqueuer(pool, q, hub, fs, acc, cfg.PublicURL)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		hctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := pool.Ping(hctx); err != nil {
			slog.Warn("health check", "err", err)
			_ = httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false})
			return
		}
		_ = httpx.OK(w, map[string]any{"ok": true, "role": cfg.Role})
	})
	sessions.Register(mux)
	(&signin.Handlers{SignIn: signIn, Sessions: sessions, TrustedProxies: cfg.TrustedProxies}).Register(mux)
	(&feishu.OAuthHandlers{Auth: userAuth, Sessions: sessions, Feishu: fs, Authorized: enq.Authorized}).Register(mux)
	(&conversations.Handlers{Conversations: conversations.New(pool, acc), Sessions: sessions, Access: acc, Runs: enq, Confirmations: confirms, Hub: hub}).Register(mux)
	(&tasks.Handlers{Tasks: ts, Sessions: sessions}).Register(mux)
	adminService := admin.New(pool, cs, ms)
	(&admin.Handlers{Admin: adminService, Sessions: sessions}).Register(mux)
	(&models.Handlers{Models: ms, Sessions: sessions}).Register(mux)
	(&atlas.Handlers{Atlas: atlas.New(pool, adminService), Sessions: sessions, Hub: hub}).Register(mux)
	(&connectors.Handlers{Connectors: cs, Sessions: sessions, Feishu: fs, Authorized: enq.Authorized}).Register(mux)
	(&sandbox.Handlers{Sandbox: sbx, Sessions: sessions}).Register(mux)
	(&skills.Handlers{Skills: sk, Sessions: sessions}).Register(mux)
	(&files.Handlers{Files: fl, Sessions: sessions, Access: acc, Feishu: fs, Auth: userAuth, SaveToFeishu: saveToFeishu}).Register(mux)
	(&integrations.Handlers{Integrations: integrations.New(pool, fs, box, hub, cfg.PublicURL), Sessions: sessions}).Register(mux)
	(&persona.Handlers{Sessions: sessions}).Register(mux)
	mux.Handle("/api/", httpx.Handle(func(w http.ResponseWriter, r *http.Request) error {
		return &httpx.Error{Status: http.StatusNotFound, Message: "Cannot " + r.Method + " " + r.URL.Path}
	}))
	if h := web.Handler(cfg.WebDist); h != nil {
		mux.Handle("/", h)
	}

	listener := &feishu.Listener{Feishu: fs, Pool: pool, Messages: enq, Confirmations: confirms}
	listenerDone := make(chan struct{})
	go func() { defer close(listenerDone); listener.Run(live) }()

	srv := &http.Server{Addr: fmt.Sprintf(":%d", cfg.Port), Handler: httpx.Logger(mux), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("orvia listening", "version", version, "role", cfg.Role, "port", cfg.Port, "publicUrl", cfg.PublicURL)
	select {
	case err = <-errc:
	case <-ctx.Done():
	}

	// 先等 run 收尾，再断开飞书和网页推送，最后关闭网页接口。
	if worker != nil {
		worker.Stopping()
		q.Stop()
	}
	stopLive()
	<-listenerDone
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	return err
}
