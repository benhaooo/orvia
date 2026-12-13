# Orvia

企业级 Agent 平台：管理员接入企业系统、配置智能体，员工在飞书或网页里直接查资料、办事情。

## 功能

- **飞书机器人**：私聊、群里 @ 机器人流式回复；以员工本人权限查云文档、读群聊，发消息前卡片确认。
- **网页对话**：支持账号密码、OIDC 单点登录与飞书登录；实时查看工具调用与确认操作，随时停止，刷新完整恢复。
- **电脑（沙箱）与技能**：每会话一台隔离沙箱，执行命令、读写文件、处理附件，生成文档并渲染预览，支持一键安装或从 GitHub / zip 导入通用 Agent Skills 技能。
- **连接器（MCP）**：接入企业已有系统，支持无认证、共享凭据、员工授权与身份透传，按工具开关与确认。
- **定时任务**：对话中按自然语言创建，确认后按时间表以本人权限运行并将结果发到飞书。
- **管理后台与全景**：管理智能体、模型、成员、连接器、技能、沙箱、定时任务与审计日志；全景页实时展示资源调用流向。

## 文档

完整索引见 [`docs/README.md`](docs/README.md)。常用入口：

- [项目地图](docs/project-map.html)：整体架构、核心概念、消息流程与代码目录（浏览器打开）
- [开发指南](docs/development.md)：功能实现方式与设计取舍
- [部署](docs/deployment.md)：生产部署、升级与回滚
- [AGENTS.md](AGENTS.md)：工程规则与验证要求

## 本地开发

前置依赖：Go（最新稳定版）、Node.js ≥ 22.12、pnpm、Docker。

1. 启动本地 Postgres：

   ```bash
   docker compose up -d
   ```

2. 复制配置并填写模型变量（`LLM_API_KEY`、`LLM_PROVIDER`、`LLM_MODEL`），首次启动自动导入为默认模型：

   ```bash
   cp .env.example .env
   ```

3. 安装依赖并分别启动服务端（监听 8790，自动建表）与前端（http://localhost:5173）：

   ```bash
   pnpm install
   pnpm dev
   # 另一个终端
   pnpm dev:web
   ```

4. 打开页面创建初始管理员；安装口令见服务端启动日志中的 `setupCode`（或运行 `go run ./cmd/orvia setup-code`）。

| 命令 | 作用 |
| --- | --- |
| `pnpm build` | 构建内嵌前端的二进制 `apps/server/bin/orvia` |
| `make check` | 运行全部检查（格式、lint、sqlc、测试、前端构建） |
| `make test-db` | 连接测试库跑全部测试（地址见 `.env.test`） |
| `make fmt` | 格式化 Go 和前端代码 |

更多服务端命令见 [apps/server/README.md](apps/server/README.md)。

## 飞书应用配置

在[飞书开放平台](https://open.feishu.cn/app)创建企业自建应用：

1. **应用能力**：添加「机器人」。
2. **权限管理**：在 Orvia 管理后台「接入 → 飞书」查看并开通所需的应用身份权限与用户身份权限（用户权限随开启的飞书工具动态确定）。
3. **安全设置 → 重定向 URL**：添加 `<PUBLIC_URL>/api/feishu/oauth/callback`。
4. **填凭据**：在管理后台「接入 → 飞书 → 配置」填入 App ID 与 App Secret，测试并保存（保存后自动重连；也可在首次启动前写入 `.env` 的 `FEISHU_APP_ID` / `FEISHU_APP_SECRET`）。
5. **事件与回调**（需服务运行中保存）：
   - 事件配置：选「使用长连接接收事件」，添加 `im.message.receive_v1`。
   - 回调配置：选长连接，添加 `card.action.trigger`。
6. **发布版本**：创建版本并发布给目标可用范围。
