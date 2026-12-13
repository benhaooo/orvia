# Orvia

企业级 Agent 平台：管理员把企业的平台、知识和系统接进来，配好智能体；员工在飞书里 @ 机器人或私聊，或者在网页里对话，直接让它查资料、办事。

## 功能

- **飞书机器人**：私聊、群里 @，卡片流式回复；按员工本人的权限搜索和读取文档、读群聊；发消息前弹卡片确认。
- **网页**：账号密码、企业单点登录（标准 OIDC）或飞书登录，和智能体对话，能看到工具调用过程，在网页里确认操作，随时停止，刷新后完整恢复。
- **定时任务**：员工在对话里说「每个工作日 9 点把某个群前一天的讨论总结发给我」，确认后按时以本人的权限运行，结果发到飞书。
- **电脑（沙箱）**：给智能体配一台临时电脑，每个会话一台。它在里面执行命令、读写文件，做好 PPT、Word、Excel 直接发给员工，也能存到员工自己的飞书云空间；员工在网页或飞书里发来的附件也能处理。做好的文件会渲染成图片自己检查一遍，网页上可以直接预览。推荐的 Word、PPT、Excel、PDF 技能来自 Anthropic 开源的 [skills](https://github.com/anthropics/skills)（Apache-2.0），后台一键安装。技能和 Claude、skills.sh 的格式通用，管理员可以从 GitHub 安装，在后台查看每个技能的内容、使用情况，决定哪些智能体能用；沙箱规格和网络可以按智能体单独设置。
- **连接器（MCP）**：把公司已有的系统接进来。管理员选身份方式（无需认证、共享凭据、员工本人授权、身份透传），逐个启用工具，设置哪些操作要确认，限制哪些成员和部门能用。员工在网页「我的授权」里查看和撤销授权。
- **管理后台**：用量概览、全景、智能体配置、定时任务、审计日志、成员与角色、连接器、技能、沙箱、平台接入、登录方式。首次部署时在登录页创建初始管理员（需要启动日志里的安装口令）。
- **全景**：一张实时的连接图，成员从哪个入口提问、智能体调用了哪些资源，都以光点沿连线流动的方式显示；支持实时、回放、演示三种模式。

## 文档

项目文档在 [`docs/`](docs/README.md)，和代码一起维护。从这几份开始：

- [项目地图](docs/project-map.html)：整体架构、关键概念、一条消息的处理过程、代码目录（浏览器打开）。
- [开发指南](docs/development.md)：各项功能具体怎么工作。
- [部署](docs/deployment.md)：部署和升级。
- [AGENTS.md](AGENTS.md)：改代码时必须遵守的规则。

## 本地开发

需要 Go（最新稳定版）、Node.js 22.12 或更新的版本、pnpm、Docker。

1. 启动本地 Postgres：

   ```bash
   docker compose up -d
   ```

2. 创建配置文件，并在 `.env` 中填写 `LLM_API_KEY`、`LLM_PROVIDER`、`LLM_MODEL`。首次启动时它们会导入为默认模型，之后在管理后台「模型」页管理。飞书的 App ID 和 Secret 也可以之后在管理后台填写。

   ```bash
   cp .env.example .env
   ```

3. 安装依赖：

   ```bash
   pnpm install
   ```

4. 启动服务端。它监听 8790 端口，启动时自动建表。

   ```bash
   pnpm dev
   ```

5. 在另一个终端启动网页前端，然后打开 http://localhost:5173（`/api` 代理到 8790）：

   ```bash
   pnpm dev:web
   ```

6. 第一次打开时，页面要求创建初始管理员。安装口令在服务端的启动日志中（`setupCode`）。

| 命令 | 作用 |
| --- | --- |
| `pnpm build` | 构建带网页的程序 `apps/server/bin/orvia`。 |
| `pnpm test` | 运行服务端测试。 |
| `make check` | 提交前的全部检查：格式、静态检查、生成代码、测试、前端构建。 |
| `make test-db` | 连上测试库跑全部测试，数据库测试不会跳过。地址写在 `.env.test` 的 `ORVIA_TEST_DATABASE_URL`。 |
| `make fmt` | 格式化 Go 和前端代码。 |

其他命令（直接和模型对话、生成开发用的登录会话、查看安装口令）见 [apps/server/README.md](apps/server/README.md)。

## 飞书应用配置

在[飞书开放平台](https://open.feishu.cn/app)创建企业自建应用：

1. **添加应用能力**：机器人。
2. **权限管理 · 应用身份**：
   - `im:message.p2p_msg:readonly`：读取用户发给机器人的单聊消息
   - `im:message.group_at_msg:readonly`：接收群聊中 @ 机器人的消息
   - `im:message:send_as_bot`：以应用的身份发消息
   - `im:message:update`：更新应用发送的消息（流式回复、确认卡片靠它）
   - `im:chat:readonly`：获取机器人所在的群（发消息到群时按群名查找）
   - `im:resource`（可选）：上传和下载消息里的文件、图片；智能体开启「电脑」后，收员工发来的附件、把做好的文件发回去时需要
   - `im:message:readonly`（可选）：读取被回复的消息；在群里回复一条文件消息并 @ 机器人，机器人靠它取到那个文件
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
   - `drive:file:upload` + `drive:drive.metadata:readonly`：把智能体做好的文件存到员工自己的云空间

   这份列表和管理后台「接入 → 飞书 → 配置」里勾选的员工授权范围要一致。
4. **安全设置 → 重定向 URL**：添加 `<PUBLIC_URL>/api/feishu/oauth/callback`。
5. 在管理后台「接入 → 飞书 → 配置」里填 App ID 和 App Secret，测试连接后保存（Secret 加密存进数据库，保存后各进程自动重新连接，不用重启）。也可以在 `.env` 里写 `FEISHU_APP_ID` / `FEISHU_APP_SECRET`，首次启动时会导入数据库，之后以后台为准。
6. **事件与回调**（保存时服务要在运行）：
   - 事件配置：订阅方式选「使用长连接接收事件」，添加「接收消息」`im.message.receive_v1`
   - 回调配置：订阅方式同样选长连接，添加「卡片回传交互」`card.action.trigger`（确认卡片的按钮靠它）
7. **创建版本并发布**，可用范围先选自己或测试的同事。
