# Orvia 服务端（Go）

## 运行与命令

配置从环境变量或仓库根目录 `.env` 读取（变量列表见 `.env.example`）；启动时自动执行迁移并初始化默认租户与智能体。`ROLE` 说明见 [部署](../../docs/deployment.md)。

| 命令 | 作用 |
| --- | --- |
| `go run ./cmd/orvia` | 启动服务端（默认监听 8790；可用 `WEB_DIST=../web/dist` 指定前端构建目录） |
| `go run ./cmd/orvia ask "现在几点了？"` | 直接读 `LLM_*` 环境变量与模型对话，不连数据库和飞书 |
| `go run ./cmd/orvia dev-session "测试用户" admin` | 仅限开发：创建测试成员并打印 `orvia_sid` cookie 值 |
| `go run ./cmd/orvia setup-code` | 打印创建初始管理员所需的安装口令（由 `SECRET_KEY` 派生） |

## 构建与测试

| 命令 | 作用 |
| --- | --- |
| `make` | 构建前端并编译当前平台二进制 `bin/orvia` |
| `make linux` | 构建前端并编译 `bin/orvia-linux-amd64` |
| `make test` | 运行测试（跳过数据库测试；跑全量见根目录 `make test-db`） |
| `make generate` | 改 `queries/` 或加迁移后重新生成 `internal/platform/db/query` |

## 数据库

- **表结构**：`internal/platform/db/baseline.sql` 为基线，增量迁移放在 `internal/platform/db/migrations`（goose 格式），启动自动执行。
- **查询代码**：SQL 写在 `queries/`（按领域分文件），由 `make generate`（sqlc）生成 `internal/platform/db/query/`，不手改生成文件。
- **后台聚合接口**：管理后台列表与统计由 Postgres 用 `json_agg` 直接拼 JSON，字段名即前端消费字段名。

## 模型

模型服务和模型在管理后台「模型」页维护（详见 [开发指南](../../docs/development.md)「模型与上下文」）。支持三种接口协议：

| `api` | 接口协议 | 示例 |
| --- | --- | --- |
| `openai` | Chat Completions | OpenAI、DeepSeek、通义、豆包、vLLM |
| `anthropic` | Messages | Claude |
| `google` | Gemini | Gemini |

- `LLM_*` 环境变量（定义见 `.env.example`）仅在首次启动时导入为默认模型，以及供 `orvia ask` 使用；之后以后台配置为准。
- 对话历史存在 `messages.data`，采用与厂商无关的格式（`user`、`assistant`、`toolResult`、`compaction`），切换模型或协议后会话可继续。
