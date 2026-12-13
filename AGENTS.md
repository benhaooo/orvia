# AGENTS.md

本文件只写必须遵守的规则。

`docs/development.md` 和 `apps/server/README.md` 说明设计和产品行为。这两份文档可能比代码旧。文档和代码不一致时，以代码为准，并改正文档。

本文件中的用词以 [`docs/writing.md`](docs/writing.md) 的术语表为准。所有文字（文档、注释、错误信息、界面文案、提示词）都遵守该写作规范。

## 前提

- **没有旧数据。** 没有需要保留的线上数据。
  - 不为旧数据写代码。这包括回填、旧数据的特殊分支、旧格式的解析。
  - 改表时，直接改成正确的最终结构。
  - 第一次发布前，把所有迁移合并成一个基线。
- **一个部署对应一个租户。**
  - 所有表都有 `tenant_id`。查询必须按租户过滤。
  - 不新增不分租户、只取「第一个」的查找（例如 `FirstApp`、`FirstTenant`）。
  - 按当前租户取数据。

## 注释

只为以下内容写注释：

- 反直觉设计的原因。
- 外部系统、协议、浏览器的怪癖和硬限制。
- 类型表达不了的约定。例如：
  - 枚举的取值范围。
  - JSONB 字段的结构。
  - `null`、`0`、`-1` 的特殊含义。
  - 调用顺序，例如「X 返回 Z 时才能调用 Y」。
  - 心跳约定和权限约定。
- 编译器和工具指令：`//go:embed`、`//nolint`、`oxlint-disable`、`-- name:`、`-- +goose`。

不写以下注释：

- 复述函数名、类型名、字段名的注释。
- 给直白代码写的步骤说明。
- 装饰用的分割线。
- 没有新信息的 GoDoc 或 JSDoc。

改代码时，改正或删除已经不对的注释。

## 工程规则

### 后端代码组织

- 一个领域一个包。包内分三层：
  - `handlers.go` 只解析请求、调用 service、写响应。
  - `service.go` 等文件放业务规则。
  - 数据库只通过 `query` 包访问。SQL 写在 `apps/server/queries/`，由 sqlc 生成代码。
- 业务错误用 `apperr` 返回。handler 不自己选择 HTTP 状态码。
- `internal/platform` 是基础设施，不引用业务包。
- 业务包之间的组装放在 `cmd/orvia`。
- 新迁移放在 `internal/platform/db/migrations`，文件名用 `000N_说明.sql`（goose 格式）。
- 改了 `queries/` 或加了迁移后，运行 `make -C apps/server generate`。

### 前端代码组织

- 导入用 `@/…`。
- `ui/` 和 `layout/` 不引用 `features/`，也不处理业务数据。
- `features/` 中的模块之间，只引用对方 `index.ts` 导出的内容。
- 接口数据用 TanStack Query。每个模块在自己的 `api.ts` 中定义查询和修改。修改成功后，刷新受影响的查询。
- 界面状态用 zustand，放在模块的 `store.ts` 中。
- 组件不直接调用 `api()`。
- 颜色和字号用 `styles/tokens.css` 中的令牌（例如 Tailwind 类名 `bg-panel`、`text-muted`）。画布上的颜色也从令牌读取（见 `features/admin/atlas/theme.ts`）。例外：第三方品牌标识的颜色。
- 交互组件（下拉、对话框、侧滑面板、菜单、提示、开关、复选框、轻提示）用 `ui/` 中的组件。这些组件的行为基于 Radix。
- 图标从 `ui/icons.tsx` 引用。
- 不用浏览器原生的 `<select>`、`confirm()`、`alert()` 和 `title` 提示。

### 文件大小

- 一个文件做一件事。组件、输出端（sink）、工具集成各占一个文件。
- 文件超过 400 行时拆分。现有超长文件，改到时拆分。

### 文档同步

- 文档和代码在同一次改动中更新：
  - 加了迁移：更新 `docs/database.html`。
  - 架构、模块或关键流程变了：更新 `docs/project-map.html` 和 `docs/development.md`。
  - 加了新文档：登记到 `docs/README.md` 的索引表。
- 每类内容只写在一个文档中。各类内容的位置见 `docs/README.md`。

### 枚举值

- 每组取值只定义一次。例如：run 的 `status`、会话的 `kind`、`source.type`、`provider`、特殊工具名。
- Go 中用带类型的字符串加常量，例如 `type RunStatus string`。
- 把类型放在管理这组取值的包里。
- 多个包都要用、放在哪里都会循环引用时，把类型放进一个小包。这个小包不引用其他业务包。
- 数据库字段保持 `text`。
- 前端把对应的联合类型写在该模块的 `types.ts` 中。在注释中写明对应的后端类型。
- 新代码不直接写字面量。改到含字面量的旧代码时，换成常量。

### 接口数据的类型

- 每种网页事件（`events`）的 `data` 定义一个结构体。不用 `map[string]any` 拼数据。
- 前端用按 `type` 字段区分的联合类型接收事件。
- 工具描述约定（`_meta.orvia`，见 `internal/platform/tooldesc`）是客户适配服务的接口。只做不影响旧适配服务的修改。

### 认证和身份

- 所有写操作路由都经过 `Sessions.Required`、`Admin` 或 `Public`。这三个封装做同源检查。
  - 公开的 `POST`、`DELETE` 路由也适用，例如登出。
  - 不直接用 `httpx.Handle` 挂写操作路由。
- 以成员身份开始工作前，确认成员状态是 `active`。以下代码路径都适用：
  - 网页请求。
  - 飞书消息入队。
  - 卡片回调。
  - 定时任务触发。
  - OAuth 回调。
  - 登录匹配、身份关联、合并成员用到的 SQL。

  只在网页登录时检查不够。
- 管理员停用成员时：
  1. 删除该成员的全部登录会话。
  2. 停用该成员的全部定时任务。
- 成员修改或删除密码时，删除该成员的其他登录会话。
- OAuth 回调和账号关联回调中，检查完成回调的人。这个人必须是发起的人。把发起人的 ID 放在 `state` 中。

### 凭据

- 凭据用 `crypto.Box` 加密后再存库。
- 不把凭据写进日志。
- 不把凭据放进沙箱。
- 凭据只发给它所属的地址。
- 不把部署级密钥（例如 `LLM_API_KEY`）发给管理员或成员能填写的地址。需要其他地址时，为该地址另设凭据。

### 外部平台

- 跨包接口的签名中不出现平台类型。平台类型例如：飞书身份、卡片状态、附件。
  - 适用于 `runs` 的 `Sink`、`actions` 的 `Presenter`、`tools.Context`、`runs.Source`。
  - 这些接口用中立类型。
  - 平台代码放在该平台自己的包或子包中。
- 只有一个平台时，不为不存在的平台建抽象层。只保证接口签名中没有平台类型。这样以后可以直接接入新平台。

### 执行和并发

- 一个会话同时只执行一个 run。部分写入依赖这一点，例如消息的 `seq`。
- 这类写入失败时，让 run 失败。不能只记日志后继续。
- 每次改状态都带前置条件，例如 `where status = 'queued'`。检查影响行数。不无条件改状态。
- 以下内容放在同一个事务中：业务写入、入队（`InsertTx`）、事件、NOTIFY。
- 不可撤销的外部调用不放进事务。例如：发飞书消息、调连接器、开沙箱。
- 为每个外部调用确定：调用失败时员工看到什么。
- 每个外部服务调用都设超时。
- 每次等待人工操作都设上限。

### 数据增长

- 新表随使用持续变大时，写明保留期限和清理方式。不需要清理时，写明原因。
- 大块二进制数据放进 Postgres 前，确认 Postgres 是合适的位置。大块二进制数据例如：文件、预览、压缩包。写明大小上限。

### 测试

- 每个 bug 修复都带一个能复现该 bug 的回归测试。
- 改动涉及登录、鉴权、停用、合并成员、租户隔离时，补负例测试。例如：
  - 停用的成员不能登录。
  - 停用成员的飞书消息不启动 run。
  - 停用成员的定时任务不启动 run。
  - 成员删除密码后，服务端拒绝旧的登录会话。
- 依赖数据库的测试用 `dbtest.Pool(t)` 取库（`internal/platform/db/dbtest`）。每个测试拿到一个刚迁移好、只给它用的库，测试结束时删掉。
- 运行数据库测试：`make test-db`。
  - 测试库地址取环境变量 `ORVIA_TEST_DATABASE_URL`，没有时读仓库根目录的 `.env.test`（不提交）。
  - 地址是一个 `postgres://` 地址，连哪个库都行，但角色要能建库和删库。
  - 这个 Postgres 里会留一个迁移好的模板库 `orvia_test_tpl_…`，迁移变了会换成新的。不要用存着数据的 Postgres。

> **注意：** 不设置 `ORVIA_TEST_DATABASE_URL` 时，数据库测试会跳过，`go test` 和 `make check` 仍然显示通过。`make test-db` 在没设置时直接失败。

- 改动安全边界后，运行 `make test-db`。在改动说明中写明已运行。

## 验证

- 提交前运行 `make check`，全部通过才算通过。格式不对时运行 `make fmt`。
- `make check` 依次运行：
  - Go：`golangci-lint run`（含 gofumpt、gci 格式检查）、`go tool sqlc compile`、`go tool sqlc diff`（生成的代码是最新的）、`go test`。
  - 前端：Oxfmt 格式检查、Oxlint（含类型感知规则）、类型检查和构建。
- 两边都没有告警，保持为零。确实要例外时，在那一行写明原因：
  - Go：`//nolint:<linter> // 原因`。
  - 前端：`// oxlint-disable-next-line <rule> -- 原因`。
- 配置在 `apps/server/.golangci.yml` 和 `apps/web/.oxlintrc.json`、`apps/web/.oxfmtrc.json`。
- PR 和 `main` 上，GitHub Actions 跑同样的 `make check` 和 `make test-db`（`.github/workflows/check.yml`）。没通过不合并。
- 数据库测试：`make test-db`，见「测试」。
- 重新生成 sqlc 代码：`make -C apps/server generate`
  - 不手动修改 `apps/server/internal/platform/db/query/` 中的文件。
