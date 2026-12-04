# 开发指南

改代码之前先看这份：整体怎么运转、代码放在哪、要守哪些约定。服务端的细节（数据库、模型接口、包的划分）见 [apps/server/README.md](../apps/server/README.md)。

## 架构

服务端是一个 Go 程序，加一个 Postgres。网页打包在程序里；接入层和 worker 是同一个程序的两种角色（`ROLE`）。

```
飞书 ──长连接──►┐                                                   ┌──► 模型（OpenAI / Anthropic / Gemini 接口）
                接入层 ──写 run + 入队（同一个事务）──► Postgres ──► worker ──► 公司系统（连接器，MCP）
浏览器 ─HTTP/SSE─►┘   ▲                                              │  ├──► 飞书开放平台（员工身份 / 机器人身份）
                      │                                              │  └──► 沙箱服务（E2B 接口，每个会话一台电脑）
                      └──── LISTEN/NOTIFY：网页事件、停止、全景 ◄─────┘
       Postgres 里：业务数据、任务队列（River）、定时任务的下次运行时间、飞书长连接状态
```

- **接入层**：收飞书事件（长连接，不需要公网回调地址），找到发消息的人和会话，记一条 run 放进队列，马上返回。
- **worker**：从队列取 run，加载会话历史，按智能体配置组装模型和工具（内置工具、连接器工具和电脑），跑调用循环。飞书来的消息先回一张「思考中」卡片，再随着输出不断更新；每条消息、每次工具调用都实时落库。
- **同一个会话的 run 依次执行**（Postgres advisory lock），不同会话并行。
- **回复去哪**：飞书来的消息，回复是一张不断更新的卡片；网页来的消息，worker 把过程写成事件存库，并用 NOTIFY 通知接入层，浏览器通过 SSE 接收，断线后按事件 id 续传。两种入口共用同一套队列、worker 和工具。
- **确认**：有副作用的工具先在入口里弹确认（飞书卡片按钮 / 网页按钮），决定写进 `pending_actions`，等待中的 worker 读到后再执行。
- **停止**：网页点停止，接入层用 NOTIFY 通知正在执行的 worker 中断。
- 一个进程可以同时当接入层和 worker（`ROLE=all`），也可以拆开部署、各自扩容，共用同一个 Postgres。

更完整的图和一条消息的处理过程见[项目地图](project-map.html)，每张表的字段见[数据表关系图](database.html)。

## 代码结构

```
apps/server               Go 服务端，包的划分见 apps/server/README.md
  cmd/orvia/              入口：按 ROLE 组装并启动
  internal/platform/      基础设施：配置、加密、数据库和迁移、查询代码（sqlc 生成）、队列、通知、HTTP
  internal/agent/         调用循环、三种模型接口、历史整理
  internal/<领域>/        auth、feishu、conversations、runs、tools、actions、tasks、admin、atlas、integrations、connectors、sandbox …
  queries/                所有 SQL，每个领域一个文件

apps/web/src
  app/                    入口路由、窄栏导航
  lib/                    请求封装、查询客户端（query.ts）、格式化、本地存储
  ui/                     设计系统：图标、按钮、徽标、头像、卡片、表单、下拉、对话框、菜单、提示、表格、Markdown（不含业务）
  layout/                 应用外框（窄栏 + 浮起的主面板 + 右侧面板）、页头
  styles/                 设计令牌（tokens.css）、Markdown 排版、动效
  features/               业务模块，各自带类型、接口数据（api.ts）、界面状态（store.ts）、组件，对外只通过 index.ts 暴露
    auth/  chat/  sources/  tasks/  grants/  admin/（按页面再分：overview、atlas、agents、audit、members、connectors、sandbox、integrations、tasks）

apps/sandbox              沙箱镜像（Dockerfile）：Python、Office 库、LibreOffice、中文字体

docs/                     项目文档
```

可配置的清单放在代码里：连接器模板在 `apps/server/internal/connectors/catalog.go`，后台推荐安装的技能在 `apps/server/internal/sandbox/recommended.go`，全景的资源清单在 `apps/server/internal/atlas/catalog.go`，飞书接入页的平台、权限和技能在 `apps/server/internal/integrations/catalog.go`。

## 约定

- **后端**：一个领域一个包，分三层：`handlers.go` 收发请求，`service.go` 放业务规则，数据库只通过 `query` 包访问（SQL 在 `queries/`，sqlc 生成代码）。`internal/platform` 是基础设施，被业务包使用；接入层和 worker 在 `cmd/orvia` 里按角色组装。
- **前端**：`ui/` 和 `layout/` 不认识业务数据；`features/*` 之间只引用对方 `index.ts` 导出的东西；颜色、字号一律用 `tokens.css` 里的令牌（Tailwind 类名 `bg-panel`、`text-muted`、`border-line` …），不写死色值；画布上的颜色也从令牌读取（见 `features/admin/atlas/theme.ts`）。
- **数据和状态**：接口来的数据（列表、详情）用 TanStack Query，每个模块在自己的 `api.ts` 里定义查询和修改，修改成功后刷新受影响的查询；界面状态（打开了哪个会话、实时事件流、面板开关）用 zustand，放在模块的 `store.ts`。组件不直接调 `api()`。
- **交互组件**（下拉、对话框、侧滑面板、菜单、提示、开关、复选框、轻提示）都在 `ui/` 里：行为用 [Radix](https://www.radix-ui.com/primitives)（键盘、焦点、无障碍、定位），样式用我们的令牌；图标用 Lucide，统一从 `ui/icons.tsx` 引用。不用浏览器原生的 `<select>`、`confirm()`、`alert()` 和 `title` 提示，不同浏览器长得不一样，也和我们的风格不搭。
- 一个文件做一件事：组件、sink、工具集成各占一个文件，超过三四百行就该拆。
- 依赖单向：前端导入用 `@/…`，`ui` 只被 `features` 引用；后端 `internal/platform` 只被业务包引用。
- 改了 `apps/server/queries/` 或加了迁移，在 `apps/server` 里运行 `make generate`。
- 文档跟着代码一起改：数据库加了迁移，更新[数据表关系图](database.html)；架构、模块或关键流程变了，更新[项目地图](project-map.html)和这份指南。

## 内置工具

| 工具                                                 | 做什么                                                                                                               | 身份                       |
| ---------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- | -------------------------- |
| `current_time`                                     | 当前日期时间                                                                                                         | —                         |
| `search_docs`                                      | 搜索云文档和知识库；不带关键词时可以列出「我创建的」「最近编辑 / 打开的」                                            | 员工本人                   |
| `read_doc`                                         | 读取新版文档 / 知识库页面的正文                                                                                      | 员工本人                   |
| `list_my_chats`                                    | 列出员工所在的群                                                                                                     | 员工本人                   |
| `read_chat`                                        | 读取员工所在群聊最近的消息；**在群里提问时只能读当前这个群**                                                   | 员工本人                   |
| `create_scheduled_task`                            | 创建定时任务：按 cron 时间表、以创建人的权限运行，结果发到飞书（本人私聊或机器人所在的群），**创建前需要确认** | 员工本人                   |
| `list_scheduled_tasks` / `manage_scheduled_task` | 查看、暂停、恢复、删除、立即运行自己的定时任务                                                                       | —                         |
| `send_message`                                     | 给群或某个人发消息，**发之前在对话里弹卡片让发起人确认**                                                       | 机器人（找人时用员工本人） |

连接器的工具不在这张表里：管理员接入连接器后逐个启用，模型看到的名字是「连接器标识__工具名」。

**电脑（沙箱）**：在智能体编辑页（`/admin/agents/<id>`）的「能力」里打开「电脑」，规格、网络和技能就在它下面设置。打开后智能体多出这些工具：`bash`（执行命令）、`view`（看文件、目录和图片）、`create_file`、`str_replace`（改文件）、`present_files`（把成品交给员工），在飞书身份下还有 `save_to_feishu`（以员工身份存到他的飞书云空间）。

- 一次回复最多调用 30 轮模型，打开电脑的智能体 60 轮；轮数用完时让模型停下来汇报做到哪了，不会没有回复。
- 每个会话一台沙箱，模型第一次用到时才开，空闲自动暂停，多久不用就销毁；群聊整个群共用一台。
- 命令输出在服务端最多保留开头和结尾各 512 KB，中间省略；连接沙箱服务 10 秒、等它开始回应 2 分钟就算失败，回复结束时收集成品最多等 2 分钟，卡住的沙箱不会一直锁住会话。同一个进程里，统计运行台数和开新沙箱是一步完成的，同时开的会话不会超过上限。
- 定时清理处理所有还有沙箱或文件的租户，包括从没保存过沙箱设置、或已经停用沙箱的。
- 沙箱里固定三个目录：`/workspace/inputs/` 放员工发来的附件，`/workspace/outputs/` 放成品，`/skills/` 是这个智能体能用的技能（每次开机重新写入）。
- 附件和 `outputs/` 里的成品存进文件库（`files` 表），同一路径内容变了就记新版本；沙箱重建时把附件和最新版成品放回去。过程文件只在沙箱里。
- 交付：`present_files` 交的文件，回复结束后飞书里发文件消息、网页里显示在回复下面；模型一个都没交时，run 结束时把新增或改动的成品当作交付发出。
- 沙箱里没有任何凭据；要用员工身份的事照旧走现有工具。网络策略只管沙箱自己往外连，内网地址任何时候都访问不到。
- 模型能看图时（`LLM_VISION` 或智能体 `model.vision`），`view` 图片会把图片发给模型；提示词要求做好的文件转成图片逐页检查（技能有自己的做法就按技能，没有就 LibreOffice 转 PDF、`pdftoppm` 转图片）。
- 技能是按英文写的，中文的习惯写在提示词里（`chineseDocs`）：A4、日期和金额格式、Office 自带的中文字体（微软雅黑、宋体、黑体，公文用方正小标宋、仿宋_GB2312、楷体_GB2312），中英文混排要同时设东亚字体和西文字体。
- 沙箱模板从 `apps/sandbox/Dockerfile` 构建，用到的库和字体都预装在里面：Python 办公库、Node（pptxgenjs、docx、exceljs、react-icons、sharp、Playwright 和无头 Chromium）、LibreOffice、poppler、pandoc、qpdf、Tesseract（含中文）、中文字体、.NET 9 SDK 和 .NET 8 运行时。Office 的中文字体不能随镜像分发，fontconfig 把微软雅黑、宋体、仿宋等映射到字宽相同的思源字体，Arial、Calibri、Cambria 等也有字宽相同的替代字体，所以预览里的排版检查可信。.NET 项目统一编译到 `/opt/dotnet-artifacts`（根目录的 `Directory.Build.props`），所以只读的 `/skills` 里的项目也能编译；`minimax-docx` 的 C# 项目在镜像里预先编译好，更新这个技能后要重建镜像。沙箱服务启动命令时不带镜像的环境变量，所以 Dockerfile 把需要的变量写进 `/etc/profile.d/orvia-env.sh`（命令都用 `bash -l` 执行）。沙箱内核默认拒绝大块内存预留，Chromium 会崩，所以每次开机把 `vm.overcommit_memory` 设为 1。
- 规格：管理员在「沙箱」页把沙箱服务上的模板加为规格（起名、写说明、选默认），CPU、内存和预装软件在构建模板时确定，Orvia 从服务的 `GET /templates` 读出来展示。智能体可以单独选规格和网络（`agents.computer`），没选的跟随默认。每台沙箱记下创建时的模板和网络（`sandboxes.template`、`network`），同一个会话换了智能体或改了设置时换一台新的，附件和成品照常放回去。
- 构建新模板（以 CubeSandbox 为例，在沙箱服务所在的服务器上做，后台「沙箱 → 规格 → 怎么构建模板」有同样的步骤）：
  1. 需要换预装软件就改 `apps/sandbox/Dockerfile`；`MINIMAX_SKILLS_REF` 要和后台装的 minimax-docx 版本一致。只换 CPU、内存可以跳过。
  2. 起一个只监听本机的临时镜像仓库（`registry:2`，`127.0.0.1:5000`），`docker build` 后推上去。构建时服务器要能上网。
  3. `cubemastercli tpl create-from-image --image <镜像> --alias <模板名> --cpu <千分之一核> --memory <MB> --writable-layer-size 2Gi --enable-inject-envd --envd-path <envd 路径>`。进度连接偶尔会断（报 invalid connection），任务其实还在跑：用 `cubemastercli tpl status --job-id …` 确认 READY，别名没生效时用 `tpl set-alias` 补上。
  4. 模板出现在后台「沙箱服务上的模板」里后，添加为规格。确认能用后删掉临时仓库和镜像；系统盘超过 80% 时 Cube 拒绝新建沙箱，磁盘紧时先用 `cubemastercli tpl delete` 删旧模板。
- 附件：网页上传（`POST /api/conversations/{id}/uploads`，随消息带上文件 id）、飞书单聊发文件，或在群里回复一条文件消息并 @ 机器人。都存进文件库，run 开始时放进 `inputs/`。
- 过程中每次命令或写文件后，系统列一次 `outputs/`，有变化就发 `outputs` 网页事件，文件面板实时显示正在做的文件。
- 预览：PPT、Word、Excel、PDF 第一次在网页上打开预览时，在沙箱里转成每页图片（会话的沙箱还开着就用它，否则临时开一台），存进 `file_previews`，之后直接读。

**技能**：格式和 Claude、Codex、skills.sh 通用（Agent Skills：带 `SKILL.md` 的文件夹，开头的 YAML 写 `name`、`description`）。

- 技能都由管理员在部署后安装，没有内置的。「添加技能」里有一组推荐技能（`recommended.go`：Word 用 MiniMax 的 minimax-docx，PPT、Excel、PDF 处理用 Anthropic 的 pptx、xlsx、pdf，另有 MiniMax 的精美 PDF、Anthropic 的海报设计和主题配色、waza 的文字润色），一键安装；沙箱镜像里的依赖按这些技能配。内网连不上 GitHub 时上传 zip。
- 每个技能有一张中文名片（`skills.profile`：中文名、一句话用途、能做什么、分类、图标、员工可以怎么说），后台和智能体编辑页都按名片显示。推荐技能的名片写在 `recommended.go` 里；其他技能安装后由网关在后台用部署的默认模型读 `SKILL.md` 生成（`profile.go`，启动时补上缺的，失败的一小时后再试）。管理员可以编辑，也可以重新生成。名片只给人看，智能体仍按 `SKILL.md` 使用技能。
- 后台「技能」页按分类列出技能，停用的收在最后。详情页左边是能做什么、员工可以怎么说、最近使用，右边是哪些智能体能用和技术信息（英文名、来源、许可证、版本），原始的 `SKILL.md` 和文件从技术信息里打开。审计日志里 `view` 读了 `/skills/<名字>/` 下的文件，或 `bash` 命令里提到这个路径，就算这次运行用了这个技能。
- 管理员可以从 GitHub（`owner/repo`、仓库里某个文件夹的链接）或 skills.sh 链接安装，也可以上传 zip；技能文件夹打包存进 `skills` 表。从 codeload.github.com 下载仓库压缩包（不受 GitHub API 每小时 60 次的限制）。SKILL.md 没写明许可证、只写「见 LICENSE.txt」时，按技能文件夹里的许可证文件识别，没有就用仓库根目录的。
- 每次开机把这个智能体能用的技能（`agents.skills`，为空表示全部已启用的）写进沙箱的 `/skills/<名字>/`，提示词里列出每个技能的说明和位置。
- 工具参数也接受其他 AI 的叫法（`file_path` → `path`、`content` → `file_text`、`old_string` → `old_str`、`new_string` → `new_str`）。
- 为其他 AI 写的技能也能直接用：沙箱里 `/mnt/skills/public`、`/mnt/user-data/uploads`、`/mnt/user-data/outputs`、`~/.claude/skills` 都指向对应目录；提示词说明了工具名的对应（`bash_tool`、`Bash` → `bash`，`Read` → `view` 等）。缺少的依赖在网络开放时可以现装。

**定时任务**：每个任务记着下次运行时间，worker 每分钟检查一次到点的任务（多个 worker 时只在其中一个上检查），停机期间错过的只补跑一次。运行时不能弹确认，所以定时任务里用不了发消息、管理任务和需要确认的连接器工具；结果由系统发出，失败只通知创建人。每次运行的过程记在任务自己的会话里。

**员工授权**：员工第一次用到需要本人身份的工具时，机器人会私聊发一张授权卡片。授权后令牌加密存库、自动刷新；飞书拒绝令牌时会自动作废并重新请求授权。连接器的员工授权同理，员工在网页「我的授权」里可以撤销。
