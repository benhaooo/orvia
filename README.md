# Orvia

企业级 Agent 平台：管理员把企业的平台、知识和权限接进来，配好智能体；员工在飞书里 @ 机器人或单聊，直接让它查资料、办事。

当前进度：
- **飞书机器人**：单聊、群里 @，卡片流式回复；按员工本人权限搜索 / 读取文档；发消息前弹卡片确认。
- **网页**：飞书账号登录，和智能体对话（流式、工具调用过程、网页内确认、随时停止，刷新后完整恢复）。
- **管理后台**：用量概览、全景、智能体配置（提示词、工具）、审计日志、成员与角色、平台接入（飞书的凭证、运行状况、技能，以后的钉钉、企业微信也在这里）。第一个登录网页的人自动成为管理员。
- **全景**：一张实时的连接图——成员从哪个入口提问、智能体调用了哪些资源，都以光点沿连线流动的方式显示。支持实时、回放最近一段时间、演示三种模式，点任意节点看详情，可全屏展示。资源清单在 `apps/server/internal/atlas/catalog.go`。

## 架构

服务端是一个 Go 程序，加一个 Postgres。网页打包在程序里；接入层和 worker 是同一个程序的两种角色（`ROLE`）。

```
飞书 ──长连接──►┐                                                   ┌──► 模型（OpenAI / Anthropic / Gemini 接口）
                接入层 ──写 run + 入队（同一个事务）──► Postgres ──► worker
浏览器 ─HTTP/SSE─►┘   ▲                                              │  └──► 飞书开放平台（员工身份 / 机器人身份）
                      └──── LISTEN/NOTIFY：网页事件、停止、全景 ◄─────┘
       Postgres 里：业务数据、任务队列（River）、定时任务的下次运行时间、飞书长连接状态
```

- **回复去哪**：飞书来的消息，回复是一张不断更新的卡片；网页来的消息，worker 把过程写成事件存库，并用 NOTIFY 通知接入层，浏览器通过 SSE 接收，断线后按事件 id 续传。两种入口共用同一套队列、worker 和工具。
- **确认**：有副作用的工具先在入口里弹确认（飞书卡片按钮 / 网页按钮），决定写进 `pending_actions`，等待中的 worker 读到后再执行。
- **停止**：网页点停止，接入层用 NOTIFY 通知正在执行的 worker 中断。

- **接入层**：收飞书事件（长连接，不需要公网回调地址），找到发消息的人和会话，记一条 run 放进队列，马上返回。
- **worker**：从队列取 run，加载会话历史，按智能体配置组装模型和工具，跑调用循环。回复先发一张「思考中」卡片，再随着输出不断更新；每条消息、每次工具调用都实时落库。
- **同一个会话的 run 依次执行**（Postgres advisory lock），不同会话并行。
- 一个进程可以同时当接入层和 worker（`ROLE=all`），也可以拆开部署、各自扩容，共用同一个 Postgres。

## 代码结构

```
apps/server               Go 服务端，结构和约定见 apps/server/README.md
  cmd/orvia/              入口：按 ROLE 组装并启动
  internal/platform/      基础设施：配置、加密、数据库和迁移、查询代码（sqlc 生成）、队列、通知、HTTP
  internal/agent/         调用循环、三种模型接口、历史整理
  internal/<领域>/        auth、feishu、conversations、runs、tools、actions、tasks、admin、atlas、integrations …
  queries/                所有 SQL，每个领域一个文件

apps/web/src
  app/                    入口路由、窄栏导航
  lib/                    请求封装、查询客户端（query.ts）、格式化、本地存储
  ui/                     设计系统：图标、按钮、徽标、头像、卡片、表单、下拉、对话框、菜单、提示、表格、Markdown（不含业务）
  layout/                 应用外框（窄栏 + 浮起的主面板 + 右侧面板）、页头
  styles/                 设计令牌（tokens.css）、Markdown 排版、动效
  features/               业务模块，各自带类型、接口数据（api.ts）、界面状态（store.ts）、组件，对外只通过 index.ts 暴露
    auth/  chat/  sources/  tasks/  admin/（按页面再分：overview、atlas、agents、audit、members、channels、tasks）
```

约定：

- **后端**：一个领域一个包，分三层：`handlers.go` 收发请求，`service.go` 放业务规则，数据库只通过 `query` 包访问（SQL 在 `queries/`，sqlc 生成代码）。`internal/platform` 是基础设施，被业务包使用；接入层和 worker 在 `cmd/orvia` 里按角色组装。
- **前端**：`ui/` 和 `layout/` 不认识业务数据；`features/*` 之间只引用对方 `index.ts` 导出的东西；颜色、字号一律用 `tokens.css` 里的令牌（Tailwind 类名 `bg-panel`、`text-muted`、`border-line` …），不写死色值；画布上的颜色也从令牌读取（见 `features/admin/atlas/theme.ts`）。
- **数据和状态**：接口来的数据（列表、详情）用 TanStack Query，每个模块在自己的 `api.ts` 里定义查询和修改，修改成功后刷新受影响的查询；界面状态（打开了哪个会话、实时事件流、面板开关）用 zustand，放在模块的 `store.ts`。组件不直接调 `api()`。
- 交互组件（下拉、对话框、侧滑面板、菜单、提示、开关、复选框、轻提示）都在 `ui/` 里：行为用 [Radix](https://www.radix-ui.com/primitives)（键盘、焦点、无障碍、定位），样式用我们的令牌；图标用 Lucide，统一从 `ui/icons.tsx` 引用。不用浏览器原生的 `<select>`、`confirm()`、`alert()` 和 `title` 提示，不同浏览器长得不一样，也和我们的风格不搭。
- 一个文件做一件事：组件、sink、工具集成各占一个文件，超过三四百行就该拆。
- 依赖单向：前端导入用 `@/…`，`ui` 只被 `features` 引用；后端 `internal/platform` 只被业务包引用。

## 本地开发

需要 Go（最新稳定版）、Node.js ≥ 22.12、pnpm、Docker。

```bash
docker compose up -d
```

```bash
cp .env.example .env
```

```bash
pnpm install
```

```bash
pnpm dev
```

`docker compose` 起本地 Postgres；`.env` 里填 `LLM_API_KEY`（飞书 App ID / Secret 也可以之后在管理后台填）；`pnpm dev` 启动服务端，监听 8790，启动时自动建表。

网页前端另开一个终端运行 `pnpm dev:web`，打开 http://localhost:5173（`/api` 会代理到 8790）。本地没有飞书登录时，生成一个开发用的会话，在浏览器里设成 `orvia_sid` cookie：

```bash
cd apps/server && go run ./cmd/orvia dev-session "测试用户" admin
```

不接飞书也能试模型和调用循环：

```bash
cd apps/server && go run ./cmd/orvia ask "现在几点了？"
```

`pnpm build` 构建网页并编译出带网页的程序 `apps/server/bin/orvia`；`pnpm test` 跑服务端测试。改了 `apps/server/queries/` 或加了迁移，在 `apps/server` 里运行 `make generate`。

## 飞书应用配置

在[飞书开放平台](https://open.feishu.cn/app)创建企业自建应用：

1. **添加应用能力**：机器人。
2. **权限管理 · 应用身份**：
   - `im:message.p2p_msg:readonly`：读取用户发给机器人的单聊消息
   - `im:message.group_at_msg:readonly`：接收群聊中 @ 机器人的消息
   - `im:message:send_as_bot`：以应用的身份发消息
   - `im:message:update`：更新应用发送的消息（流式回复、确认卡片靠它）
   - `im:chat:readonly`：获取机器人所在的群（发消息到群时按群名查找）
   - `contact:contact.base:readonly` + `contact:user.base:readonly`（可选）：获取用户姓名；不开的话，员工授权之前名字显示为「飞书用户」
3. **权限管理 · 用户身份**（员工授权后，工具用员工本人的权限调用）：
   - `offline_access`：拿到刷新令牌，员工不用反复授权
   - `search:docs:read`：搜索云文档
   - `docx:document:readonly`：读取新版文档
   - `wiki:wiki:readonly`：读取知识库
   - `contact:user:search`：按名字找人（发消息给某人时用）
   - `im:chat:readonly`：列出员工所在的群
   - `im:message:readonly`：读取员工所在会话的聊天记录
   - `contact:user.base:readonly`：聊天记录里显示发言人的名字

   这份列表和管理后台「接入 → 飞书 → 配置」里勾选的员工授权范围要一致。
4. **安全设置 → 重定向 URL**：添加 `<PUBLIC_URL>/api/feishu/oauth/callback`。
5. 在管理后台「接入 → 飞书 → 配置」里填 App ID 和 App Secret，测试连接后保存（Secret 加密存进数据库，保存后各进程自动重新连接，不用重启）。也可以在 `.env` 里写 `FEISHU_APP_ID` / `FEISHU_APP_SECRET`，首次启动时会导入数据库，之后以后台为准。
6. **事件与回调**（保存时服务要在运行）：
   - 事件配置：订阅方式选「使用长连接接收事件」，添加「接收消息」`im.message.receive_v1`
   - 回调配置：订阅方式同样选长连接，添加「卡片回传交互」`card.action.trigger`（确认卡片的按钮靠它）
7. **创建版本并发布**，可用范围先选自己或测试的同事。

## 工具

| 工具 | 做什么 | 身份 |
|---|---|---|
| `current_time` | 当前日期时间 | — |
| `search_docs` | 搜索云文档和知识库；不带关键词时可以列出「我创建的」「最近编辑 / 打开的」 | 员工本人 |
| `read_doc` | 读取新版文档 / 知识库页面的正文 | 员工本人 |
| `list_my_chats` | 列出员工所在的群 | 员工本人 |
| `read_chat` | 读取员工所在群聊最近的消息；**在群里提问时只能读当前这个群** | 员工本人 |
| `create_scheduled_task` | 创建定时任务：按 cron 时间表、以创建人的权限运行，结果发到飞书（本人私聊或机器人所在的群），**创建前需要确认** | 员工本人 |
| `list_scheduled_tasks` / `manage_scheduled_task` | 查看、暂停、恢复、删除、立即运行自己的定时任务 | — |
| `send_message` | 给群或某个人发消息，**发之前在对话里弹卡片让发起人确认** | 机器人（找人时用员工本人） |

**定时任务**：员工在对话里说「每个工作日 9 点把 XX 群前一天的讨论总结发给我」，确认后就会按时运行。每个任务记着下次运行时间，worker 每分钟检查一次到点的任务（多个 worker 时只在其中一个上检查），停机期间错过的只补跑一次。运行时不能弹确认，所以定时任务里用不了发消息、管理任务这几个工具；结果由系统发出，失败只通知创建人。每次运行的过程记在任务自己的会话里，网页的「定时任务」页面可以查看、暂停、立即运行；管理员能看到全公司的任务。

员工第一次用到需要本人身份的工具时，机器人会私聊发一张授权卡片。授权后令牌加密存库、自动刷新；飞书拒绝令牌时会自动作废并重新请求授权。
