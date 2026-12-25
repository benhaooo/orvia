<p align="center">
  <img src="docs/images/hero.webp" alt="Orvia：部署在自己手里，接入公司每一个系统" width="100%">
</p>

<p align="center">
  <a href="https://github.com/benhaooo/orvia/actions/workflows/check.yml"><img alt="check" src="https://github.com/benhaooo/orvia/actions/workflows/check.yml/badge.svg"></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white">
  <img alt="React" src="https://img.shields.io/badge/React-19-61DAFB?logo=react&logoColor=black">
  <img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&logoColor=white">
  <img alt="MCP" src="https://img.shields.io/badge/MCP-connectors-f08a3c">
</p>

<p align="center">
  <b>可自部署的企业 Agent 平台。</b>跑在你自己的服务器上，用连接器接入 ERP、CRM、OA 等公司已有系统，员工在飞书或网页里直接查资料、办事情。
</p>

<p align="center">
  <a href="#快速开始">快速开始</a> ·
  <a href="docs/project-map.html">架构总览</a> ·
  <a href="docs/deployment.md">部署</a> ·
  <a href="docs/README.md">全部文档</a>
</p>

<br>

## 员工：说一句话，事情就办完

员工交代一件事，智能体自己拆步骤：在电脑里写脚本、运行、检查结果，最后交付成品。每一步做了什么、花了多久都列在回复上方；成品在右侧直接预览和下载。同样的对话也可以在飞书私聊或群里 @ 机器人完成。

<img src="docs/images/chat.webp" alt="网页对话：智能体在电脑里写脚本、画图，成品在右侧预览" width="100%">

## 管理员：每一次调用都看得见

全景页实时展示「谁 → 从哪个入口 → 找哪个智能体 → 调了哪个系统」。每一次工具调用都记入审计日志。截图为全景页的演示模式，成员均为模拟数据。

<img src="docs/images/atlas.webp" alt="全景：成员、入口、智能体与企业资源之间的实时调用" width="100%">

## 能做什么

<table>
  <tr>
    <td width="33%" valign="top">
      <h3>🏠 自部署</h3>
      一个二进制加一个 PostgreSQL。会话、文件和凭据都存在自己的库里，凭据加密存储。
    </td>
    <td width="33%" valign="top">
      <h3>🔌 连接器（MCP）</h3>
      接入 ERP、CRM、OA 和自建系统。支持无认证、共享凭据、员工授权与身份透传，每个工具可单独开关和要求确认。
    </td>
    <td width="33%" valign="top">
      <h3>🪪 员工本人权限</h3>
      以员工本人身份访问飞书和连接器，只能看到他本来就有权限的内容；有副作用的操作先请本人确认。
    </td>
  </tr>
  <tr>
    <td width="33%" valign="top">
      <h3>💬 飞书机器人</h3>
      私聊或在群里 @ 机器人，流式回复。查云文档、读群聊，发消息前先用卡片确认。
    </td>
    <td width="33%" valign="top">
      <h3>🖥️ 网页对话</h3>
      支持账号密码、OIDC 单点登录与飞书登录。实时查看工具调用，随时停止，刷新后完整恢复。
    </td>
    <td width="33%" valign="top">
      <h3>🧰 电脑与技能</h3>
      每个会话一台隔离沙箱：执行命令、读写文件、处理附件、生成文档并预览。一键安装或导入 Agent Skills 技能。
    </td>
  </tr>
  <tr>
    <td width="33%" valign="top">
      <h3>⏰ 定时任务</h3>
      在对话里用自然语言创建，确认后按时间表以本人权限运行，结果发到飞书。
    </td>
    <td width="33%" valign="top">
      <h3>🛰️ 管理后台与全景</h3>
      管理智能体、模型、成员、连接器、技能和沙箱；全景页实时展示资源调用流向。
    </td>
    <td width="33%" valign="top">
      <h3>📜 审计日志</h3>
      每次工具调用记一条：谁发起、哪个智能体、调了什么、参数、结果和耗时。
    </td>
  </tr>
</table>

## 工作方式

服务端是内嵌前端的 Go 单文件二进制，数据存在 PostgreSQL。完整的模块、消息流程和代码目录见 [`docs/project-map.html`](docs/project-map.html)（下载后用浏览器打开）。

<img src="docs/images/flow.webp" alt="工作方式：入口 → 智能体 → 确认 → 企业资源，结果流式回到原入口" width="100%">

## 快速开始

前置依赖：Go（最新稳定版）、golangci-lint v2（CI 用 v2.16.0）、Node.js ≥ 22.12、pnpm、Docker。

1. 启动本地 Postgres 并准备配置（在 `.env` 填入 `SECRET_KEY`、`LLM_API_KEY`、`LLM_PROVIDER`、`LLM_MODEL`；`SECRET_KEY` 用 `openssl rand -hex 32` 生成）：

   ```bash
   docker compose up -d
   cp .env.example .env
   ```

2. 安装依赖并分别启动服务端（监听 8790，自动建表）与前端（http://localhost:5173）：

   ```bash
   pnpm install
   make dev
   # 另一个终端
   make dev-web
   ```

3. 打开页面创建初始管理员；安装口令见服务端启动日志中的 `setupCode`。

所有开发、测试、生成、检查与构建命令统一由根目录 [`Makefile`](Makefile) 提供，运行 `make` 查看完整列表；服务端专用 CLI 子命令见 [`apps/server/README.md`](apps/server/README.md)。

<details>
<summary><b>飞书应用配置</b>（接入飞书机器人时需要）</summary>

<br>

在[飞书开放平台](https://open.feishu.cn/app)创建企业自建应用：

1. **应用能力**：添加「机器人」。
2. **权限管理**：对照管理后台「接入 → 飞书」开通所需的应用身份权限与用户身份权限。
3. **安全设置 → 重定向 URL**：添加 `<PUBLIC_URL>/api/feishu/oauth/callback`。
4. **填凭据**：在管理后台「接入 → 飞书 → 配置」填入 App ID 与 App Secret，测试并保存（也可在首次启动前写入 `.env`）。
5. **事件与回调**（需服务运行中保存）：
   - 事件配置：选「使用长连接接收事件」，添加 `im.message.receive_v1`。
   - 回调配置：选长连接，添加 `card.action.trigger`。
6. **发布版本**：创建版本并发布给目标可用范围。

</details>

## 文档

完整索引见 [`docs/README.md`](docs/README.md)。参与开发前先读 [`AGENTS.md`](AGENTS.md)（工程规则）和 [`docs/writing.md`](docs/writing.md)（写作规范与术语）。
