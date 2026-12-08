# Orvia 服务端（Go）

一个程序、一个 Postgres。网页前端在构建时打进二进制。接入层和 worker 是同一个程序的两种角色，用 `ROLE` 切换：

- `gateway`：HTTP 接口、网页、飞书长连接；把消息记成 run，并在同一个事务里放进任务队列。
- `worker`：执行队列里的 run，以及每分钟一次的定时任务检查（多个 worker 时只在其中一个上跑）。
- `all`（默认）：两者都跑。

接入层和 worker 之间不直接通信，都经过 Postgres：

| 用途           | 做法                                                                                                                               |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| 任务队列       | River（`run`、`scheduled_tick`、`connectors_check`、`sandbox_cleanup` 四种任务）                                           |
| 定时调度       | `scheduled_tasks.next_run_at`，到点由 `scheduled_tick` 创建 run                                                                |
| 实时通知       | LISTEN/NOTIFY：`orvia_conv`（网页事件）、`orvia_abort`（停止）、`orvia_activity`（全景）、`orvia_channels`（接入配置变更）、`orvia_action`（确认结果） |
| 飞书长连接状态 | `integration_status` 表                                                                                                          |

## 运行

```bash
go run ./cmd/orvia
```

配置读环境变量，也会读当前目录或仓库根目录的 `.env`（变量见仓库根目录的 `.env.example`）。启动时自动执行迁移、创建租户和默认智能体。

开发前端时，用 `WEB_DIST=../web/dist` 指向 Vite 的构建目录，或者单独跑 `pnpm --filter @orvia/web dev`（`/api` 代理到 8790）。

命令行：

```bash
go run ./cmd/orvia ask "现在几点了？"
```

```bash
go run ./cmd/orvia dev-session "测试用户" admin
```

```bash
go run ./cmd/orvia setup-code
```

`ask` 不经过数据库和飞书，直接和默认模型对话；`dev-session` 生成一个本地测试用户的会话，把输出设成浏览器的 `orvia_sid` cookie；`setup-code` 打印首次创建管理员时要填的安装口令（由 `SECRET_KEY` 算出，还没有管理员时启动日志里也会打印）。

## 构建与测试

```bash
make
```

```bash
make linux
```

```bash
make test
```

`make` 先构建网页、复制到 `web/static`，再编译出 `bin/orvia`；`make linux` 编译 Linux amd64 版本。

## 数据库

- 表结构：`internal/platform/db/baseline.sql` 是早期版本建的表，之后的变更是 `internal/platform/db/migrations` 里的 goose 迁移，启动时自动执行。
- 查询：所有 SQL 写在 `queries/` 里，每个领域一个文件。改了查询或加了迁移后运行 `make generate`，sqlc 会对照表结构检查每条 SQL，并在 `internal/platform/db/query` 生成带类型的 Go 代码；这个目录的内容都由 `make generate` 产生，改动从 `queries/` 入手。
- 管理后台的列表和统计接口，由 Postgres 直接拼出 JSON（`json_agg`），字段名就是网页读取的名字。

## 模型

支持三种接口，其他厂商一般都提供其中一种：

| `api`       | 接口             | 例子                               |
| ------------- | ---------------- | ---------------------------------- |
| `openai`    | Chat Completions | OpenAI、DeepSeek、通义、豆包、vLLM |
| `anthropic` | Messages         | Claude                             |
| `google`    | Gemini           | Gemini                             |

默认模型用 `LLM_API`、`LLM_PROVIDER`、`LLM_MODEL`、`LLM_BASE_URL`、`LLM_API_KEY` 配置；智能体可以单独设 `model`（`{ api, provider, model, baseUrl }`）。`api` 不填时按 `provider` 推断：`anthropic`、`google` / `gemini` 各自对应，其余都按 OpenAI 兼容处理。模型能看图时设 `LLM_VISION=true`（智能体的 `model` 里是 `vision: true`），工具返回的图片才会发给模型。模型的上下文窗口用 `LLM_CONTEXT_WINDOW` 设（智能体的 `model` 里是 `contextWindow`），不设时用已知值（`internal/agent/model.go` 的 `contextWindows`），未知按 128000 token；整理上下文的上限用 `LLM_COMPACT_LIMIT` 设（智能体的 `model` 里是 `compactLimit`），默认 200000。

对话历史存在 `messages.data`，格式与早期版本相同（`user` / `assistant` / `toolResult`），换模型或换接口后老会话可以接着用；整理上下文留下的摘要是 `compaction` 消息。

## 代码结构

```
cmd/orvia/           入口：读配置，按 ROLE 组装并启动；ask、dev-session 两个命令
internal/
  platform/          基础设施，不引用业务包
    config/          环境变量
    crypto/          凭证加密（AES-256-GCM）、链接签名
    db/              连接池、迁移（goose，基线是早期版本建的表；River 自己的表）
      query/         sqlc 生成的查询代码
    apperr/          业务错误的种类（参数不对、不存在、无权），由 httpx 换成状态码
    notify/          LISTEN/NOTIFY：一条收听连接，进程内分发
    queue/           任务队列（River）和任务类型
    httpx/           JSON、错误格式、SSE
  agent/             调用循环、三种模型接口、历史整理、消息格式
  auth/              登录会话、登录和管理员校验、同源检查
  signin/            怎么登录：首次创建管理员、账号密码、OIDC 身份源、登录页可用的方式
  feishu/            应用注册表、开放平台客户端、卡片、员工授权、OAuth、长连接
  access/            谁能打开哪个会话
  events/            网页事件：写库并通知
  runs/              入队（接入层）、执行与输出（worker）、提示词
  tools/             工具目录和各个工具
  actions/           需要确认的操作
  tasks/             定时任务：校验、调度、接口
  conversations/     网页对话接口和事件流
  connectors/        连接器：MCP 客户端、OAuth、身份透传、工具快照、每日检查；原生工具包（飞书）
  sandbox/           电脑：沙箱客户端（E2B 接口）、工具、技能安装（含推荐技能）、文件库、预览、清理
  admin/ atlas/ integrations/   管理后台：概览、智能体、审计、成员；全景；接入
  setup/             启动时的初始化
queries/             所有 SQL，每个领域一个文件
web/                 内嵌的网页
```

约定：

- 分三层：handler（`handlers.go`）只解析请求、调用 Service、写响应；Service（`service.go` 等）放业务规则；数据库只通过 `query` 包访问。
- 业务错误用 `apperr`（`apperr.Invalidf`、`apperr.ErrNotFound`）返回，handler 不需要自己判断状态码。
- 依赖是单向的：`platform` 不引用业务包，业务包之间通过接口或显式依赖组装，组装都在 `cmd/orvia`。
- 任务队列和通知各有一个接口（`queue.Enqueuer`、`notify.Notifier`），以后换 Redis 或 NATS 只需加一个实现。
- 加迁移：在 `internal/platform/db/migrations` 里新建 `000N_说明.sql`（goose 格式），然后 `make generate`。
