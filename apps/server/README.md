# Orvia 服务端（Go）

开发、构建、测试与代码生成均在仓库根目录通过 `make` 执行（运行 `make` 查看列表）；环境变量定义见根目录 `.env.example`。

## CLI 子命令

在 `apps/server` 目录下运行（启动服务端可用 `WEB_DIST=../web/dist` 指定前端构建目录）：

| 命令 | 作用 |
| --- | --- |
| `go run ./cmd/orvia ask "现在几点了？"` | 直接读 `LLM_*` 与模型对话，不连数据库和飞书 |
| `go run ./cmd/orvia dev-session "测试用户" admin` | 仅限开发（`APP_ENV=production` 时拒绝，正式镜像已设置）：创建测试成员并打印 `orvia_sid` cookie 值 |
| `go run ./cmd/orvia setup-code` | 打印创建初始管理员的安装口令 |
| `go run ./cmd/orvia version` | 打印版本号（构建镜像时写入，本地为 `dev`） |

## 数据库补充

- 迁移只有 goose 文件 `internal/platform/db/migrations/*.sql`，`00001_init.sql` 是首次发布前合并的完整基线；启动时自动执行。sqlc 也只对照这个目录校验查询。
- 管理后台列表与统计由 Postgres 用 `json_agg` 直接拼 JSON，字段名即前端消费字段名。

## 模型协议

模型管理与上下文机制见 [开发指南](../../docs/development.md)「模型与上下文」。支持三种协议：

| `api` | 接口协议 | 示例 |
| --- | --- | --- |
| `openai` | Chat Completions | OpenAI、通义、豆包、vLLM |
| `anthropic` | Messages | Claude、DeepSeek（`https://api.deepseek.com/anthropic`） |
| `google` | Gemini | Gemini |

对话历史存在 `messages.data`，采用与厂商无关的格式（`user`、`assistant`、`toolResult`、`compaction`），切换模型或协议后会话可继续。

智能体打开「联网搜索」后，各协议按自己的标准写法声明搜索：`anthropic` 加 `web_search_20250305` 工具，`openai` 加 `web_search_options`，`google` 加 `google_search` 工具。服务不支持时由服务决定忽略还是报错；DeepSeek 只在 Anthropic 兼容接口上认这个写法。
