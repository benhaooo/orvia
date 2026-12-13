# Orvia 服务端（Go）

本文说明怎么运行、构建和测试服务端，以及数据库和模型的配置。

- 整体架构和代码目录：见[项目地图](../../docs/project-map.html)。
- 接入层和 worker 之间怎么协作：见[开发指南](../../docs/development.md)的「接入层和 worker 之间」。
- 必须遵守的规则：见 [AGENTS.md](../../AGENTS.md)。
- 部署和升级：见[部署](../../docs/deployment.md)。

## 运行

```bash
go run ./cmd/orvia
```

- 配置从环境变量读取。程序也读取当前目录或仓库根目录中的 `.env`。变量见仓库根目录的 `.env.example`。
- 启动时自动执行迁移，创建租户和默认智能体。
- `ROLE` 决定进程的角色：`all`（默认）、`gateway`、`worker`。说明见[部署](../../docs/deployment.md)的「角色」。
- 开发前端时，用 `WEB_DIST=../web/dist` 指向 Vite 的构建目录。或者单独运行 `pnpm --filter @orvia/web dev`，它把 `/api` 代理到 8790 端口。

## 命令

| 命令 | 作用 |
| --- | --- |
| `go run ./cmd/orvia` | 启动服务端。 |
| `go run ./cmd/orvia ask "现在几点了？"` | 直接和默认模型对话。不经过数据库和飞书。 |
| `go run ./cmd/orvia dev-session "测试用户" admin` | 只用于开发：创建一个测试成员，打印它的登录会话。把输出设成浏览器的 `orvia_sid` cookie。 |
| `go run ./cmd/orvia setup-code` | 打印创建初始管理员时要填的安装口令。口令由 `SECRET_KEY` 算出。还没有管理员时，启动日志中也会打印。 |

## 构建和测试

| 命令 | 作用 |
| --- | --- |
| `make` | 构建网页，复制到 `web/static`，再编译出 `bin/orvia`。 |
| `make linux` | 同上，编译 Linux amd64 版本：`bin/orvia-linux-amd64`。 |
| `make test` | 运行测试。依赖数据库的测试会跳过；在仓库根目录运行 `make test-db` 才会跑它们，见 [AGENTS.md](../../AGENTS.md) 的「测试」。 |
| `make generate` | 改了 `queries/` 或加了迁移后，重新生成查询代码。 |

## 数据库

- 表结构：`internal/platform/db/baseline.sql` 是基线，之后的变更是 `internal/platform/db/migrations` 中的 goose 迁移。启动时自动执行。
- 查询：所有 SQL 写在 `queries/` 中，每个领域一个文件。`make generate` 用 sqlc 对照表结构检查每条 SQL，并在 `internal/platform/db/query` 生成带类型的 Go 代码。
- `internal/platform/db/query` 中的文件全部由 `make generate` 生成。修改从 `queries/` 开始。
- 管理后台的列表和统计接口由 Postgres 直接拼出 JSON（`json_agg`）。JSON 的字段名就是网页读取的字段名。

## 模型

模型服务和模型在管理后台的「模型」页维护，存在 `model_services` 和 `models` 两张表中。机制见[开发指南](../../docs/development.md)的「模型」。

支持三种接口协议。其他厂商一般提供其中一种。

| `api` | 接口 | 例子 |
| --- | --- | --- |
| `openai` | Chat Completions | OpenAI、DeepSeek、通义、豆包、vLLM |
| `anthropic` | Messages | Claude |
| `google` | Gemini | Gemini |

`LLM_*` 环境变量只在两个地方使用：

- 首次启动时，接入层把它们导入为第一个模型服务和默认模型。之后以后台为准，修改环境变量不再生效。
- `orvia ask` 命令不连数据库，直接读它们。

| 环境变量 | 说明 |
| --- | --- |
| `LLM_API_KEY` | 密钥。不设置时不导入。 |
| `LLM_PROVIDER` | 服务商预设：`deepseek`、`openai`、`anthropic`、`google`、`qwen`、`doubao`。其他值按自定义的 OpenAI 兼容接口处理。 |
| `LLM_MODEL` | 模型名。不设置时不导入。 |
| `LLM_API` | 接口协议。不填时按 `LLM_PROVIDER` 推断。 |
| `LLM_BASE_URL` | 接口地址。不填时用预设的地址；自定义服务商必须填写。 |
| `LLM_VISION` | 设为 `true` 表示模型能看图。 |
| `LLM_CONTEXT_WINDOW`、`LLM_COMPACT_LIMIT`、`LLM_MAX_TOKENS` | 上下文窗口、整理上限、最长回答。不填时分别按预设值或 128000、200000、8192 token。 |

对话历史存在 `messages.data`，格式和模型接口无关（`user`、`assistant`、`toolResult`）。换模型或换接口后，会话可以继续。整理上下文留下的摘要是 `compaction` 消息。
