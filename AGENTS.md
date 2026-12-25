# AGENTS.md

本文件只写必须遵守的规则。所有文字遵守 [`docs/writing.md`](docs/writing.md) 的规范与术语。

## 前提

- **没有旧数据。** 不写回填、旧数据兼容分支或旧格式解析；改表直接改成最终结构，首次正式发布前（预览版不算）把迁移合并为基线。
- **一个部署对应一家企业。** 业务表不带 `tenant_id`；企业级设置只放在单行表 `deployment`。
- **单例由约束保证。** 只能有一个的东西用单行表或唯一索引保证，并按条件精确取（如 `where is_default`），不按创建时间取第一个。可能不存在时返回明确的「未配置」错误（如 `feishu.ErrNotConfigured`）；必然存在时查不到就是程序错误。
- **不替员工挑选。** 智能体等选择由员工或管理员显式给出，后端不做「第一个」之类的兜底。

## 注释

只写以下注释：

- 反直觉设计的原因、外部系统/协议/浏览器的怪癖与硬限制。
- 类型表达不了的约定（枚举范围、JSONB 结构、`null`/`0`/`-1` 特殊含义、调用顺序、心跳与权限约定）。
- 编译器与工具指令（`//go:embed`、`//nolint`、`oxlint-disable`、`-- name:`、`-- +goose`）。

不写复述标识符、解释直白代码、装饰分割线或无新信息的 GoDoc/JSDoc。改代码时同步修正或删除过期注释。

## 工程规则

### 后端代码组织

- 一个领域一个包，包内分三层：`handlers.go`（解析请求、调 service、写响应）、`service.go` 等（业务规则）、`query`（数据库访问，SQL 写在 `apps/server/queries/`，由 sqlc 生成）。
- 业务错误用 `apperr` 返回，handler 不自行选择 HTTP 状态码。
- `internal/platform` 不引用业务包；业务包组装放在 `cmd/orvia`。
- 新迁移放在 `internal/platform/db/migrations`，文件名 `000NN_说明.sql`（5 位编号，goose 格式）。
- 改 `queries/` 或加迁移后运行 `make generate`，不手改 `internal/platform/db/query/`。

### 前端代码组织

- 统一用 `@/…` 导入；`ui/` 和 `layout/` 不引用 `features/`，也不处理业务数据。
- `features/` 模块间只引用对方 `index.ts` 导出的内容。
- 接口数据用 TanStack Query，定义在各模块 `api.ts` 中，修改成功后刷新受影响的查询；组件不直接调用 `api()`。
- 界面状态用 zustand，放在模块 `store.ts` 中。
- 颜色和字号使用 `styles/tokens.css` 令牌（画布颜色见 `features/admin/atlas/theme.ts`），第三方品牌标识颜色除外。
- 交互组件用 `ui/`（基于 Radix），图标从 `ui/icons.tsx` 引入；不用原生 `<select>`、`confirm()`、`alert()` 和 `title` 提示。

### 文件大小

- 一文件一职责（组件、输出端 sink、工具集成各占一文件）；超过 400 行时拆分（新增职责或大改现有超长文件时拆分，小修不强行扩散改动范围）。

### 文档同步

- 每类内容只写在一处（位置见 [`docs/README.md`](docs/README.md)），代码与文档同一次改动更新：
  - 加迁移：更新 `docs/database.html`。
  - 改架构、模块或关键流程：更新 `docs/project-map.html` 和 `docs/development.md`。
  - 加新文档：登记到 `docs/README.md`。

### 枚举与接口类型

- 每组枚举只定义一次：Go 用带类型的字符串加常量（如 `type RunStatus string`），放在管理该值的包（若会循环引用则放独立小包），数据库字段保持 `text`。
- 前端联合类型写在对应模块 `types.ts`，注释标明后端类型。新代码及改到的旧代码不用字面量。
- 时间线的每种条目和推送（`timeline`）都定义结构体，不用 `map[string]any`；前端用按 `kind`、`type` 区分的联合类型接收。
- 工具描述约定（`_meta.orvia`，见 `internal/platform/tooldesc`）是客户适配服务接口，只做向后兼容的修改。

### 认证与身份

- 所有写操作路由（含公开的 `POST`/`DELETE`，例如登出）必须经过做同源检查的 `Sessions.Required`、`Admin` 或 `Public`，不直接用 `httpx.Handle` 挂写路由。
- 以成员身份工作前，确认状态为 `active`（覆盖网页请求、飞书消息入队、卡片回调、定时任务触发、OAuth 回调，以及登录匹配/关联/合并成员 SQL）。
- 停用成员时：删除该成员全部登录会话，并停用其全部定时任务。
- 修改或删除密码时：删除该成员的其他登录会话。
- OAuth 与账号关联回调中，核对发起人 ID（放在 `state` 中）与当前完成回调的人一致。

### 凭据

- 凭据用 `crypto.Box` 加密存库；不写日志，不放进沙箱。
- 凭据只发给所属地址；不把部署级密钥（如 `SECRET_KEY`）发给管理员或成员可填的地址。

### 外部平台

- 跨包接口签名（如 `runs.Sink`、`actions.Presenter`、`tools.Context`、`runs.Source`）只用中立类型，不出现平台类型；平台代码放在各自包中。
- 单平台阶段不为假设的平台提前建抽象层，保持接口签名中立即可。

### 执行与并发

- 一个会话同时只执行一个 run（例如消息 `seq` 依赖此前提）；这类写入失败时让 run 失败，不只记日志。
- 改状态必须带前置条件（如 `where status = 'queued'`）并检查影响行数，不无条件更新。
- 业务写入、入队（`InsertTx`）、推送、NOTIFY 放同一事务；不可撤销的外部调用（发飞书消息、调连接器、开沙箱）不进事务。
- 外部调用均设超时并明确失败时员工看到的提示；等待人工操作均设上限。

### 数据增长

- 持续增长的新表写明保留期限和清理方式（不清理则写明原因）。
- 大块二进制（文件、预览、压缩包）入 Postgres 前确认合适并写明大小上限。

### 测试

- 每个 bug 修复附带回归测试。
- 涉及登录、鉴权、停用、合并成员的改动，补负例测试（例如停用成员无法登录、飞书消息或定时任务不启动 run、删密码后旧会话失效）。
- 数据库测试通过 `dbtest.Pool(t)` 获取独立迁移库并在结束后删除。
- 无库单测用 `make test`，数据库测试用 `make test-db`（开 `-race`，读取 `ORVIA_TEST_DATABASE_URL` 或 `.env.test`，角色需有建库删库权限，且勿指向存有数据的 Postgres）；均支持 `PKG=./internal/xxx RUN=TestName` 单跑。
- 前端核心纯逻辑单测使用 Vitest（`*.test.ts`），随 `make check` 运行。

> **注意：** 未设置 `ORVIA_TEST_DATABASE_URL` 时，`make check` 会跳过数据库测试并显示通过；`make test-db` 会直接失败。改动安全边界后必须运行 `make test-db` 并在改动说明中写明。

## 验证

- 提交前运行 `make check`（格式不对先运行 `make fmt`），要求全部通过且零告警；CI（`.github/workflows/check.yml`）在 PR 和 `main` 上运行 `make check` 与 `make test-db`。
- 静态检查配置位于 `apps/server/.golangci.yml`、`apps/web/.oxlintrc.json`、`apps/web/.oxfmtrc.json`。例外行必须写明原因：Go 用 `//nolint:<linter> // 原因`，前端用 `// oxlint-disable-next-line <rule> -- 原因`。

## 分支与合并

- 不直接向 `main` 提交或推送；在独立分支完成改动（前缀用 `feat/`、`fix/`、`chore/`）。
- 推送分支后创建 PR，待 CI（`check`）通过后再合并。
- 使用 Squash 合并（PR 标题即为最终提交说明，正文写清改动要点）；合并后删除远端与本地分支，切回最新 `main`。
