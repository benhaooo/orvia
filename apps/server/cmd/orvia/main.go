// Command orvia is the whole server in one program. ROLE picks what it runs: gateway (HTTP API, web app, Feishu
// long connection), worker (executes queued runs and the scheduler), or all (both, the default).
//
//	orvia                          start the server
//	orvia ask "现在几点了？"         talk to the default model from the terminal
//	orvia dev-session [name] [role] development only: print a session cookie for a local test user
//	orvia setup-code                the code the first-run form asks for (while there is no admin)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // schedules and timestamps use Asia/Shanghai even where the system has no zone files

	"github.com/riverqueue/river"

	"orvia/internal/access"
	"orvia/internal/actions"
	"orvia/internal/admin"
	"orvia/internal/agent"
	"orvia/internal/atlas"
	"orvia/internal/auth"
	"orvia/internal/connectors"
	"orvia/internal/conversations"
	"orvia/internal/feishu"
	"orvia/internal/integrations"
	"orvia/internal/persona"
	"orvia/internal/platform/config"
	"orvia/internal/platform/crypto"
	"orvia/internal/platform/db"
	"orvia/internal/platform/httpx"
	"orvia/internal/platform/notify"
	"orvia/internal/platform/queue"
	"orvia/internal/runs"
	"orvia/internal/sandbox"
	"orvia/internal/setup"
	"orvia/internal/signin"
	"orvia/internal/tasks"
	"orvia/web"
)

func main() {
	level := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "":
		err = serve(ctx, cfg)
	case "ask":
		err = ask(ctx, cfg, strings.TrimSpace(strings.Join(os.Args[2:], " ")))
	case "dev-session":
		err = devSession(ctx, cfg, os.Args[2:])
	case "setup-code":
		fmt.Println(signin.New(nil, crypto.New(cfg.SecretKey), nil, cfg.PublicURL).SetupCode())
	default:
		err = fmt.Errorf("unknown command %q", cmd)
	}
	if err != nil {
		slog.Error("orvia", "err", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, cfg *config.Config) error {
	if cfg.UsingDevSecret() {
		slog.Warn("SECRET_KEY is not set; using an insecure development key")
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, int32(max(10, cfg.WorkerConcurrency*2+6)))
	if err != nil {
		return err
	}
	defer pool.Close()
	box := crypto.New(cfg.SecretKey)
	hub := notify.New(pool)
	go hub.Run(ctx)

	fs := feishu.NewService(pool, box, cfg)
	userAuth := feishu.NewUserAuth(pool, box, fs, cfg.PublicURL)
	acts := actions.New(pool, hub)
	ts := tasks.New(pool)
	cs := connectors.New(pool, box, fs, cfg.PublicURL)
	sbx := sandbox.New(pool, box, cfg.Sandbox)
	sbx.Describe = describer(cfg)

	if cfg.Gateway {
		if err := setup.Prepare(ctx, pool, cfg, box); err != nil {
			return err
		}
	}

	opts := queue.Options{Concurrency: cfg.WorkerConcurrency}
	var worker *runs.Worker
	if cfg.Worker {
		worker = &runs.Worker{Pool: pool, LLM: cfg.LLM, Notify: hub, Feishu: fs, Auth: userAuth, Actions: acts, Tasks: ts, Connectors: cs, Sandbox: sbx}
		workers := river.NewWorkers()
		river.AddWorker(workers, worker)
		river.AddWorker(workers, &tasks.TickWorker{Tasks: ts})
		river.AddWorker(workers, &connectors.CheckWorker{Connectors: cs})
		river.AddWorker(workers, &sandbox.CleanupWorker{Sandbox: sbx})
		river.AddWorker(workers, &sandbox.ProfileWorker{Sandbox: sbx})
		river.AddWorker(workers, &sandbox.ProfileBackfillWorker{Sandbox: sbx})
		river.AddWorker(workers, &sandbox.PreviewWorker{Sandbox: sbx})
		opts.Workers = workers
		opts.Periodic = []*river.PeriodicJob{queue.EveryMinute(), connectors.Hourly(), sandbox.Every10Minutes()}
	}
	q, err := queue.New(pool, opts)
	if err != nil {
		return err
	}
	ts.Queue = q
	sbx.Jobs = q.Client

	fs.Start(ctx, hub)
	if ctx.Err() != nil {
		return nil
	}
	if cfg.Gateway {
		setup.Finish(ctx, ts)
		cs.SyncPacks(ctx)
		// Connecting or changing Feishu creates its tool pack; OnChange runs on every process, packs only here.
		fs.OnChange(func() { cs.SyncPacks(context.WithoutCancel(ctx)) })
	}

	if worker != nil {
		worker.Listen()
		// A worker may start before any gateway has migrated the database: keep trying.
		for attempt := 1; ; attempt++ {
			// Not tied to the signal: on shutdown the queue stops softly (below) instead of cancelling runs.
			err := q.Client.Start(context.WithoutCancel(ctx))
			if err == nil {
				break
			}
			if ctx.Err() != nil {
				return nil
			}
			if attempt == 1 {
				slog.Warn("job queue not ready yet, retrying", "err", err)
			}
			select {
			case <-time.After(min(time.Duration(attempt)*2*time.Second, 30*time.Second)):
			case <-ctx.Done():
				return nil
			}
		}
		defer func() {
			// Take no new runs and let the ones in flight finish; after 90 s, stop them.
			sctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			if err := q.Client.Stop(sctx); err != nil {
				hctx, hcancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer hcancel()
				_ = q.Client.StopAndCancel(hctx)
			}
		}()
		// Profiles for skills that have none (installed before they were jobs, or whose job gave up).
		if _, err := q.Client.Insert(ctx, sandbox.ProfileBackfillArgs{}, nil); err != nil {
			slog.Warn("queue skill profiles", "err", err)
		}
		slog.Info("worker started", "concurrency", cfg.WorkerConcurrency)
	}

	if !cfg.Gateway {
		<-ctx.Done()
		return nil
	}

	sessions := auth.New(pool, cfg.PublicURL)
	signIn := signin.New(pool, box, sessions, cfg.PublicURL)
	signIn.Feishu = func() bool { return fs.FirstApp() != nil }
	signIn.Announce(ctx)
	acc := access.New(pool, fs)
	enq := runs.NewEnqueuer(pool, q, hub, fs, acc)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_ = httpx.OK(w, map[string]any{"ok": true, "role": cfg.Role})
	})
	sessions.Register(mux)
	(&signin.Handlers{SignIn: signIn, Sessions: sessions}).Register(mux)
	(&feishu.OAuthHandlers{Auth: userAuth, Sessions: sessions, Feishu: fs}).Register(mux)
	(&conversations.Handlers{Conversations: conversations.New(pool, acc), Sessions: sessions, Access: acc, Runs: enq, Actions: acts, Hub: hub}).Register(mux)
	(&tasks.Handlers{Tasks: ts, Sessions: sessions}).Register(mux)
	(&admin.Handlers{Admin: admin.New(pool, cs, defaultModel(cfg)), Sessions: sessions}).Register(mux)
	(&atlas.Handlers{Atlas: atlas.New(pool, cs), Sessions: sessions, Hub: hub}).Register(mux)
	(&connectors.Handlers{Connectors: cs, Sessions: sessions, Feishu: fs}).Register(mux)
	(&sandbox.Handlers{Sandbox: sbx, Sessions: sessions, Access: acc, Feishu: fs, Auth: userAuth}).Register(mux)
	(&integrations.Handlers{Integrations: integrations.New(pool, fs, box, hub, cfg), Sessions: sessions}).Register(mux)
	(&persona.Handlers{Sessions: sessions}).Register(mux)
	mux.Handle("/api/", httpx.Handle(func(w http.ResponseWriter, r *http.Request) error {
		return &httpx.Error{Status: http.StatusNotFound, Message: "Cannot " + r.Method + " " + r.URL.Path}
	}))
	if h := web.Handler(cfg.WebDist); h != nil {
		mux.Handle("/", h)
	}

	listener := &feishu.Listener{Feishu: fs, Pool: pool, Messages: enq, Actions: acts}
	go listener.Run(ctx)

	srv := &http.Server{Addr: fmt.Sprintf(":%d", cfg.Port), Handler: httpx.Logger(mux), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("orvia listening", "role", cfg.Role, "port", cfg.Port, "publicUrl", cfg.PublicURL)
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	return nil
}

func defaultModel(cfg *config.Config) agent.ModelConfig {
	m := agent.ModelConfig{API: cfg.LLM.API, Provider: cfg.LLM.Provider, Model: cfg.LLM.Model, BaseURL: cfg.LLM.BaseURL, Vision: cfg.LLM.Vision,
		ContextWindow: cfg.LLM.ContextWindow, CompactLimit: cfg.LLM.CompactLimit}
	m.ContextWindow = m.Window()
	if m.CompactLimit == 0 {
		m.CompactLimit = agent.DefaultCompactLimit
	}
	return m
}
