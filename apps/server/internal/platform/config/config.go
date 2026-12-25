package config

import (
	"bufio"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"orvia/internal/platform/clock"
)

type Config struct {
	// Role 取值为 all、gateway 或 worker，决定当前进程启用哪些职责。
	Role    string
	Gateway bool
	Worker  bool

	Port      int
	PublicURL string
	// SecretKey 用于加密存储的凭证和签名链接；一旦更换，所有已存用户凭据与 token 都会失效。
	SecretKey   string
	DatabaseURL string
	// TrustedProxies 是 HTTPS 代理的地址段；只有来自这些地址的请求，才采信 X-Forwarded-For。
	TrustedProxies []netip.Prefix

	LLM     LLM
	Feishu  Feishu
	Sandbox Sandbox

	WorkerConcurrency   int
	DeliveryConcurrency int
	// WebDist 为前端构建产物目录；为空时使用二进制内置的静态资源。
	WebDist string
	// FixedDate 非零时，模型看到的日期固定为这一天（见 clock 包），仅用于评测。
	FixedDate time.Time
}

type LLM struct {
	// API 指定通信协议（openai、anthropic 或 google）；为空时根据 Provider 自动推断。
	API       string
	Provider  string
	BaseURL   string
	Model     string
	APIKey    string
	MaxTokens int
	Vision    bool
	// ContextWindow 为默认模型的上下文窗口大小（单位 token）；0 表示使用已知模型规格或 agent 包的默认值。
	ContextWindow int
	// CompactLimit 为默认模型触发对话摘要压缩的阈值；0 表示使用 agent 包的默认值。
	CompactLimit int
}

type Sandbox struct {
	APIURL   string
	APIKey   string
	ProxyURL string
	Domain   string
	Template string
}

// Feishu 从环境变量读取初始飞书应用配置，仅在首次初始化时写入数据库，之后由管理后台接管。
type Feishu struct {
	AppID     string
	AppSecret string
	Domain    string
}

// Load 按顺序尝试加载 .env（若存在，且不覆盖已有的环境变量），再读取进程环境变量。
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
		return nil, errors.New("SECRET_KEY is not set; generate one with: openssl rand -hex 32")
	}
	proxies, err := parsePrefixes(env("TRUSTED_PROXIES", ""))
	if err != nil {
		return nil, err
	}

	c := &Config{
		Role:           role,
		Gateway:        role != "worker",
		Worker:         role != "gateway",
		Port:           envInt("PORT", 8790),
		PublicURL:      strings.TrimRight(env("PUBLIC_URL", "http://localhost:8790"), "/"),
		SecretKey:      secret,
		TrustedProxies: proxies,
		DatabaseURL:    env("DATABASE_URL", "postgres://orvia:orvia@localhost:5432/orvia"),
		LLM: LLM{
			API:           env("LLM_API", ""),
			Provider:      env("LLM_PROVIDER", "deepseek"),
			BaseURL:       env("LLM_BASE_URL", ""),
			Model:         env("LLM_MODEL", "deepseek-flash"),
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
		},
		WorkerConcurrency:   envInt("WORKER_CONCURRENCY", 4),
		DeliveryConcurrency: envInt("DELIVERY_CONCURRENCY", 4),
		WebDist:             env("WEB_DIST", ""),
	}
	if v := env("FIXED_DATE", ""); v != "" {
		d, err := clock.ParseDate(v)
		if err != nil {
			return nil, fmt.Errorf("FIXED_DATE must be YYYY-MM-DD, got %q", v)
		}
		c.FixedDate = d
	}
	return c, nil
}

// Edition 返回未显式指定版本时的默认飞书版本：feishu（国内版）或 lark（国际版）。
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

func parsePrefixes(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for item := range strings.SplitSeq(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		p, err := netip.ParsePrefix(item)
		if err != nil {
			addr, aerr := netip.ParseAddr(item)
			if aerr != nil {
				return nil, fmt.Errorf("TRUSTED_PROXIES must list IP addresses or CIDR ranges, got %q", item)
			}
			p = netip.PrefixFrom(addr, addr.BitLen())
		}
		out = append(out, p)
	}
	return out, nil
}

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
