# AGENTS.md

架构与开发约定见 `docs/development.md` 和 `apps/server/README.md`。

## 注释规范

**不写 What，只写 Why、陷阱与契约。**

- **禁止**：复述函数/类型/字段名的注释、直白代码的步骤旁白、装饰性分割线、凑数 GoDoc/JSDoc。
- **允许**：反直觉设计的原因（Why）、外部系统/协议/浏览器怪癖与硬限制、类型无法表达的隐式契约（枚举取值、JSONB 结构、`null`/`0`/`-1` 特殊语义、心跳/权限约定）、编译器与工具指令（`//go:embed`、`eslint-disable`、`-- name:`、`-- +goose`）。
- 改代码时，同步更新或删除过时注释。

## 常用验证

- 后端：`cd apps/server && go vet ./... && go test ./... && go tool sqlc compile`
- 重新生成 sqlc：`make -C apps/server generate`（勿手改 `apps/server/internal/platform/db/query/`）
- 前端：`pnpm -r typecheck && pnpm --filter @orvia/web build`
