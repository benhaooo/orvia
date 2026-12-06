// Package config reads the process configuration from the environment (and a .env file, if there is one).
package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const devSecret = "dev-only-secret-change-me"

// Config is everything the process needs to start. Variable names are the same as in .env.example.
type Config struct {
	// Role is all, gateway or worker: which parts of the app this process runs.
	Role    string
	Gateway bool
	Worker  bool

	Port int
	// PublicURL is the address employees' browsers use to reach this server (OAuth callbacks, links in cards).
	PublicURL string
	// SecretKey encrypts stored credentials and signs links. Changing it invalidates every stored user token.
	SecretKey   string
	DatabaseURL string

	LLM     LLM
	Feishu  Feishu
	Sandbox Sandbox

	// WorkerConcurrency is how many runs one worker process executes at the same time.
	WorkerConcurrency int
	// WebDist is the directory of the built web app; empty means the copy embedded in the binary.
	WebDist string
}

// LLM is the deployment's default model; an agent can override it.
type LLM struct {
	// API is the wire protocol: openai, anthropic or google. Empty means "guess from the provider".
	API       string
	Provider  string
	BaseURL   string
	Model     string
	APIKey    string
	MaxTokens int
	// Vision: the default model accepts images.
	Vision bool
	// ContextWindow is the default model's context window in tokens; 0 means known or the agent package's default.
	ContextWindow int
	// CompactLimit is how long a conversation with the default model may grow before it is summarized; 0 means
	// the agent package's default.
	CompactLimit int
}

// Sandbox is the default sandbox service (E2B-compatible); the admin console can change it per tenant.
type Sandbox struct {
	APIURL   string
	APIKey   string
	ProxyURL string
	Domain   string
	Template string
}

// Feishu is an app given in the environment; it is copied into the database once, after that the admin console manages it.
type Feishu struct {
	AppID      string
	AppSecret  string
	Domain     string
	UserScopes []string
}

// UsingDevSecret reports whether SECRET_KEY was left unset outside production.
func (c *Config) UsingDevSecret() bool { return c.SecretKey == devSecret }

// Load reads .env (if present, without overriding variables already set) and then the environment.
func Load() (*Config, error) {
	for _, f := range []string{os.Getenv("ENV_FILE"), ".env", "../../.env"} {
		if f != "" && loadEnvFile(f) {
			break
		}
	}

	role := env("ROLE", "all")
	if role != "all" && role != "gateway" && role != "worker" {
		return nil, fmt.Errorf("ROLE must be all, gateway or worker, got %q", role)
	}
	secret := env("SECRET_KEY", "")
	if secret == "" {
		if os.Getenv("NODE_ENV") == "production" || os.Getenv("APP_ENV") == "production" {
			return nil, fmt.Errorf("missing environment variable SECRET_KEY")
		}
		secret = devSecret
	}

	c := &Config{
		Role:        role,
		Gateway:     role != "worker",
		Worker:      role != "gateway",
		Port:        envInt("PORT", 8790),
		PublicURL:   strings.TrimRight(env("PUBLIC_URL", "http://localhost:8790"), "/"),
		SecretKey:   secret,
		DatabaseURL: env("DATABASE_URL", "postgres://orvia:orvia@localhost:5432/orvia"),
		LLM: LLM{
			API:           env("LLM_API", ""),
			Provider:      env("LLM_PROVIDER", "deepseek"),
			BaseURL:       env("LLM_BASE_URL", ""),
			Model:         env("LLM_MODEL", "deepseek-v4-flash"),
			APIKey:        env("LLM_API_KEY", ""),
			MaxTokens:     envInt("LLM_MAX_TOKENS", 0),
			Vision:        env("LLM_VISION", "") == "true",
			ContextWindow: envInt("LLM_CONTEXT_WINDOW", 0),
			CompactLimit:  envInt("LLM_COMPACT_LIMIT", 0),
		},
		Sandbox: Sandbox{
			APIURL:   env("SANDBOX_API_URL", ""),
			APIKey:   env("SANDBOX_API_KEY", ""),
			ProxyURL: env("SANDBOX_PROXY_URL", ""),
			Domain:   env("SANDBOX_DOMAIN", ""),
			Template: env("SANDBOX_TEMPLATE", "orvia-sandbox"),
		},
		Feishu: Feishu{
			AppID:     env("FEISHU_APP_ID", ""),
			AppSecret: env("FEISHU_APP_SECRET", ""),
			Domain:    env("FEISHU_DOMAIN", "feishu"),
			UserScopes: strings.Fields(env("FEISHU_USER_SCOPES",
				"offline_access search:docs:read docx:document:readonly wiki:wiki:readonly contact:user:search im:chat:readonly im:message:readonly contact:user.base:readonly drive:file:upload drive:drive.metadata:readonly")),
		},
		WorkerConcurrency: envInt("WORKER_CONCURRENCY", 4),
		WebDist:           env("WEB_DIST", ""),
	}
	return c, nil
}

// Edition is the default Feishu edition for apps that don't say: feishu (China) or lark (international).
func (c *Config) Edition() string {
	if c.Feishu.Domain == "lark" {
		return "lark"
	}
	return "feishu"
}

func env(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

func envInt(name string, fallback int) int {
	if v, err := strconv.Atoi(env(name, "")); err == nil {
		return v
	}
	return fallback
}

// loadEnvFile sets KEY=VALUE lines from a file for keys not already in the environment.
func loadEnvFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return true
}
