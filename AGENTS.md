# AGENTS.md

架构与开发约定见 `docs/development.md` 和 `apps/server/README.md`。

## 注释规范

**不写 What，只写 Why、陷阱与契约。**

- **禁止**：复述函数/类型/字段名的注释、直白代码的步骤旁白、装饰性分割线、凑数 GoDoc/JSDoc。
- **允许**：反直觉设计的原因（Why）、外部系统/协议/浏览器怪癖与硬限制、类型无法表达的隐式契约（枚举取值、JSONB 结构、`null`/`0`/`-1` 特殊语义、心跳/权限约定）、编译器与工具指令（`//go:embed`、`eslint-disable`、`-- name:`、`-- +goose`）。
- 改代码时，同步更新或删除过时注释。

## 工程规范

- **跨包契约用常量，不裸写魔法字符串**：DB 枚举字段保持 `text`，但代码中跨文件或跨前后端的标识/状态（`kind`、`provider`、`status`、特殊工具 key 等）统一在单一来源定义 `const`，禁止在各包散落裸写字面量。
- **认证与会话安全不变量**：
  - 所有写操作路由（含公开的 `POST`/`DELETE`，如登出）必须经过带同源/CSRF 校验的路由封装，不裸挂 `httpx.Handle`。
  - 改密、移除密码、停用成员等变更认证状态的操作，必须同步失效该用户既有会话。
  - 登录匹配、身份绑定、账号合并类 SQL 必须显式过滤 `status = 'active'`，避免已停用账号被绕过或合并。
- **平台逻辑不渗入核心包**：接入飞书/钉钉/企微/OIDC 等外部平台时，核心业务包（`signin`、`connectors`、`sandbox`、`tools`）面向统一抽象或注册表，避免在多处散落针对单一平台的硬编码分支。
- **安全与权限边界带回归单测**：涉及登录、鉴权、停用、账号合并、跨租户隔离的改动，必须补充负例测试（如停用账号不可登录/合并、删密后旧会话失效）。

## 常用验证

- 后端：`cd apps/server && go vet ./... && go test ./... && go tool sqlc compile`
- 重新生成 sqlc：`make -C apps/server generate`（勿手改 `apps/server/internal/platform/db/query/`）
- 前端：`pnpm -r typecheck && pnpm --filter @orvia/web build`
