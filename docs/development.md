# 开发指南

说明核心功能的工作方式与设计取舍。整体架构见 [项目地图](project-map.html)，表结构见 [数据表关系图](database.html)。

## 消息与并发

- **同会话串行、跨会话并行**：worker 用 Postgres 会话级 advisory lock 锁住会话，处理该会话最早一条排队消息；拿不到锁的任务由 River 推迟 3 秒重试（等待不占 worker 槽位）。
- **合并消息**：回复进行中，同一成员再发消息时，worker 在回复开始及每步工具调用后将其并入当前 run（状态记为 `merged`，`merged_into` 指向当前 run）。飞书端可加「OK」表情回应（需可选权限 `im:message.reactions:write_only`）。群聊中他人的消息不合并，因为工具须用提问人本人的身份。
- **确认与停止**：有副作用的工具先在入口弹确认，接入层写入 `pending_actions` 并在同一事务发送 `orvia_action` NOTIFY 唤醒 worker（最多等 10 分钟）。网页点停止时，接入层发 `orvia_abort` NOTIFY 中断当前 run 及该成员排队中的消息。
- **实时推送**：飞书入口流式更新卡片；网页从快照游标开始接收 SSE 增量。

消息或图片水位线写入失败时，agent 立即停止。worker 将 run 标记为 `failed`。启动失败或 worker 中断时，worker 在同一事务写入失败状态、`run_end` 和通知。

收尾时，worker 先回收成品，再等待实时写入队列排空，最多等 10 秒。实时增量写入失败时，worker 记录告警。随后，worker 在同一事务更新 run、会话和文件交付标记，写入 `files`（有成品时）、`run_end` 和通知。交付任务也在这个事务里入队：只有成功更新一条 `running` 记录，事务才会提交，交付才会发生。网页按 `runId` 结束工具和清除正在制作的成品。

### 外部平台交付

run 的最终结果由独立的交付任务发到飞书，不由执行 run 的 worker 直接发送。因为交付任务和 run 在同一事务提交，所以进程在交付前崩溃也不会漏发；worker 提交后立即释放会话锁，飞书缓慢或不可用时不占执行槽位。交付失败不改变 run 的状态。

- **范围**：飞书对话的最终回复卡片和成品（`feishu_reply`）、定时任务的结果、成品和失败通知（`task_result`）。流式更新、工具状态、表情回应仍由执行中的 worker 尽力发送；确认卡片保持实时交互。
- **队列**：`delivery` 队列，每个 worker 进程的并发数由 `DELIVERY_CONCURRENCY` 设定（默认 4）。任务参数只记文件 id，交付时从 `files` 读内容。
- **幂等**：任务失败时 River 从头重跑。每条消息带固定的 `uuid`（`<run id>:<步骤>`，例如 `:reply`、`:file0`），飞书 1 小时内对相同 `uuid` 至多成功发送一条，所以重跑不会重复发送已送达的部分。修改卡片本身幂等。飞书文档没有说明重复请求的返回值，代码不依赖它。
- **占位卡片**：执行开始时发出的「思考中」卡片用 `:card`，发送失败时在之后的刷新中最多再试 2 次。最终回复先修改占位卡片；没有占位卡片，或它已被撤回、删除、超过 14 天时，回复一张新卡片（`:reply`）。两者用不同的 `uuid`，否则占位卡片超时但实际已发出时，新卡片会被飞书去重吞掉。
- **重试与上限**：网络错误、超时、限流（230020）和其他未知错误按 15 秒起翻倍退避重试，单次间隔最多 5 分钟，最多 12 次。每次尝试最长 5 分钟。入队超过 45 分钟后不再重试，否则重发会超出飞书的去重窗口；45 分钟里留出了单次尝试的时长和 River 回收崩溃任务的延迟（35 分钟）。
- **不可恢复的错误**：机器人不在群、消息已撤回或删除、接收者无效或不可用、群已解散、应用缺少权限（如上传文件的 `im:resource:upload`）、飞书未接入时立即停止（`feishu.Permanent`）。单个成品发不出去时，worker 回复一张提示卡片，让员工去网页下载，再继续发下一个成品。
- **最终失败**：任务记为 `cancelled`。飞书对话里员工只看到停在半截的占位卡片，完整回复仍在网页会话里。定时任务的结果没送达时，worker 通知创建者（结果本来就私聊发给创建者时除外），并把任务的最近状态记为失败。
- **顺序**：同一 run 的卡片和成品在一个任务里依次发送。跨 run 不另加串行锁：最终回复修改的是执行开始时按顺序发出的占位卡片，位置已经确定。
- **保留**：交付任务的参数含最终回复全文。River 保留已完成和已取消的任务 24 小时后删除。

### 网页时间线

`GET /api/conversations/{id}/timeline` 从业务表投影会话历史。每页默认含 20 个顶层 run，最多 100 个。网页用 `nextBefore` 加载上一页。合并消息跟随主 run 分页，顺序由 `merged_after_seq` 决定。

接入层在同一可重复读事务中读取业务表和实时缓冲。文字增量携带目标消息的 `seq`。快照只追加尚未落盘的文字。工具调用按 ID 匹配结果与确认卡。工具结果和审计记录在同一事务写入。

网页用 `liveCursor` 连接 `/stream?after=…`。同一会话的事件按事务提交顺序分配 ID。游标已清理或缓冲丢失时，接入层发送 `resync`。网页重新读取快照并从新游标续传。

## 接入层与 worker 协作

接入层和 worker 不直接通信，全部通过 Postgres 协调（任务队列与通知分别抽象为 `queue.Enqueuer`、`notify.Notifier`，便于将来替换中间件）：

| 机制 | 内容 |
| --- | --- |
| River 队列 | `default`：`run`、`scheduled_tick`（每分钟）、`connectors_check` 和 `live_events_cleanup`（每小时）、`sandbox_cleanup`（每 10 分钟）；`background`（串行）：`skill_profile`、`skill_profile_backfill`、`conversation_title`；`preview`（每 worker 串行）：`file_preview`；`delivery`（`DELIVERY_CONCURRENCY`）：`feishu_reply`、`task_result` |
| 定时调度 | `scheduled_tasks.next_run_at`，由 `scheduled_tick` 触发 |
| LISTEN / NOTIFY | `orvia_conv`（网页事件）、`orvia_abort`（停止）、`orvia_activity`（全景）、`orvia_channels`（渠道变更）、`orvia_action`（确认结果） |
| 长连接状态 | `integration_status` 表（30 秒心跳，超 90 秒视为断开） |

## 模型与上下文

### 模型管理

- **默认模型**：恰好一个（`models.is_default` 部分唯一索引保证），首个模型自动设为默认；未选模型的智能体、整理上下文、技能名片和对话标题生成均使用默认模型。
- **对话标题**：网页对话发出第一条消息时，标题先取消息前 40 个字，同事务投递 `conversation_title` 任务；默认模型据第一条消息起不超过 12 个字的短标题，仅在标题仍是这段截取文字时写回（不覆盖员工改名），并在同一事务发 `title` 网页事件让侧栏刷新。没有默认模型或调用失败时保留截取标题。
- **地址与密钥绑定**：运行时由 `models.Resolve` 从同一服务行组装地址与密钥；修改服务地址时必须重填密钥，防止旧密钥发往新地址（「测试连接」同此规则）。
- **不可用即失败**：默认模型及被智能体引用的模型（及其所属服务）不可停用或删除；运行时若模型不可用直接报错，不静默降级到其他模型。
- **费用统计**：填了单价的模型按服务商返回的 token 数计费并汇总到概览页，未填记为 0。

### 提示词缓存与上下文整理

一次 run 每步都重发完整上下文，最大化前缀缓存命中是核心约束：

- **保持前缀稳定**：系统提示词在同一会话内不变；当前时间与群聊发言人写在员工消息开头（例如 `[2026/12/5 周六 18:43] `），工具列表按固定顺序排列（连接器与工具按创建时间、ID、名称排序）。
- **Anthropic 显式缓存**：OpenAI / DeepSeek / Gemini 自动缓存（DeepSeek 的 Anthropic 兼容接口也是自动按前缀缓存，忽略标记）；Anthropic 需在最后一块内容打缓存标记（`agent/anthropic.go`）。Anthropic 协议的请求显式关闭思考，DeepSeek 在这个接口上默认开启。
- **整理上下文**：每次调用模型前，以上次服务商报的输入 token 加上新增估算值判断是否超过可用空间的 80%。
  - 可用空间 = `min(上下文窗口 - max_output, compact_limit)`（默认窗口 128000、整理上限 200000、最长回答 8192；预设模型见 `internal/models/catalog.go`）。窗口防装不下，整理上限防装得下但效果变差。
  - 触发时让模型把较早对话写成交接摘要，保留最近 3 轮原文（不超过可用空间 1/4，至少保留最后 1 轮）；可整理部分不足可用空间 1/10 时跳过。
  - 摘要存为 `role = 'compaction'` 消息（含 `keepFrom`），后续 run 从最新摘要起加载；不依赖解析各家报错做兜底。
- **清理旧图片**：上下文图片超过 20 张或 20 MB 时，仅保留最新 6 张，其余所在消息的图片替换为含路径的文字说明（模型可用 `view` 重看）。`messages` 只追加不改写：清理时把会话的 `image_pruned_before_seq` 前移到最后一条被清理消息的 `seq + 1`，后续 run 加载历史时在内存中把水位线之前的图片换成同样的说明，发送内容与清理当时一致，缓存前缀不变。按整条消息清理，水位线才能还原同样的结果。切到不支持看图的模型时过滤历史图片。

## 工具与连接器

智能体工具分三类，后两类在「连接器」页统一管理（开关、中文名、补充说明、执行前确认、审计）：

1. **内置通用工具**（`internal/tools`）：`current_time`、定时任务管理（`create_scheduled_task` 执行前需确认），以及「电脑」「联网搜索」两个开关。模型看到的「现在」（消息开头的时间戳和 `current_time`）统一从 `internal/platform/clock` 取；评测时设置 `FIXED_DATE` 可把日期固定为某一天，系统逻辑（定时任务、令牌过期）仍用真实时间。
2. **原生工具包**（目前为飞书，`internal/feishu/pack.go`）：在 `connectors` 中占一行（`kind = 'feishu'`、`auth = 'platform'`），工具不加前缀，无地址与凭据、不可删除只能停用。接入层启动及飞书配置变更时由 `connectors.SyncPacks` 同步：保留管理员的开关与备注，确认属性由代码决定（如 `send_message` 强制确认）。
3. **MCP 连接器**：管理员接入的外部 MCP 服务，模型看到的名字为 `连接器标识__工具名`。

关键约定：

- **联网搜索**：智能体工具列表含 `web_search` 时，请求带上该协议标准的搜索声明（见 `apps/server/README.md`「模型协议」），系统提示词末尾拼上搜索用法。搜索在模型服务端执行：调用和结果存为 assistant 消息里的 `serverToolCall`、`serverToolResult` 块，结果块保留提供商原始内容并原样回传给同一种协议，后续步骤才看得到搜索内容；可读的标题、网址、摘要另存一份，用于界面步骤、审计和上下文整理。
- **连接器不设可用范围**：连接器只配给智能体，能用该智能体的成员都可见同一工具列表（保证群聊换人时前缀缓存不断）；数据权限由连接器身份方式决定（员工本人授权或身份透传）。
- **动态飞书权限**：员工授权申请的 scope 由已启用的飞书工具算出（`feishu.ScopesFor`）。登录和个人页关联飞书只申请最小权限（`offline_access`、`auth:user.id:read`），避免开放平台漏开某个工具权限导致无法登录；工具调用遇缺权错误（`99991679`）时保留现有令牌并引导补授权。登录/关联若已有更高权限令牌，不降级覆盖。
- **工具描述约定**（`internal/platform/tooldesc`）：MCP 服务在工具 `_meta.orvia` 中声明类型、活动摘要参数和确认卡片字段（存在 `connector_tools.meta`），用于前端图标、摘要和形象动作；工具返回值中的 `_meta.orvia` 已不再读取。此约定面向客户适配服务，只做向后兼容修改。
- **身份透传**：向自建 MCP 适配服务传递成员 ID、姓名、邮箱、首个 OIDC 身份（`sso_iss`、`sso_sub`）及飞书 `open_id` / `union_id`，不往 Orvia 主干加客户专属代码。

## 沙箱（电脑）与技能

### 沙箱生命周期与隔离

- **能力与步数**：开启「电脑」后提供 `bash`、`view`、`create_file`、`str_replace`、`present_files`（若启用飞书 `save_to_feishu` 且成员已关联飞书则一并提供）。单次 run 最大步数由 `agents.max_turns` 控制（5–200，默认 60），剩 5 步时提醒收尾。用完时追加最后一次模型调用，要求写总结，这次回复里只执行标了 `Wrapup` 的工具（`present_files`），其余工具调用丢弃，run 可能以交付结果收尾。
- **工具串行**：模型一次回复里的多个工具调用默认并发；有副作用的工具标为 `Sequential`：会修改沙箱状态的工具（只读的 `view` 除外）、`send_message` 和建定时任务在代码里标注，外部连接器工具凡未声明只读（MCP `readOnlyHint`）的都串行，与是否需要确认无关。这些调用在这一批里单独执行，等前面的调用都结束才开始，后面的调用也等它结束，以保住模型给出的先后顺序（例如先写脚本再运行）。相邻的其他调用仍并发。
- **名额与回收**：每会话一台沙箱（群聊共用），首次调用时创建，空闲自动暂停，超期销毁（暂停台数默认上限 20）。统计并发数与占位在全局 advisory lock 事务内完成（先写空 ID 占位行，3 分钟未开好失效）；真正调用外部创建在锁外。上限在同一事务里加锁后现读，调高上限对正在排队的对话立即生效；会话沙箱名额满时最多等 5 分钟。恢复沙箱与长任务续期均刷新 `last_used_at`；定时清理残留沙箱和过期文件（即使已停用沙箱）。
- **超时与截断**：连接沙箱 10 秒、命令响应 2 分钟、收集成品 2 分钟；命令输出仅保留首尾各 512 KB。
- **目录与文件库**：`/workspace/inputs/` 放附件，`/workspace/outputs/` 放成品，`/skills/` 放技能（每次开机重写）。附件与成品版本化存进独立包 `internal/files`，重建或更换规格/网络时自动还原；`sandbox` 依赖 `files`，Office 转 PDF 反向需求通过 `files.Converter` 接口在 `cmd/orvia` 组装。
- **交付与看图**：员工只收到模型用 `present_files` 交付的文件，系统不替模型交付；run 失败或被中止时，已交付的文件照发。run 结束时 outputs/ 里新增或修改的文件都会落库，只用于沙箱重建后还原。模型支持看图时，`view` 在沙箱内将图片缩至长边 ≤ 1568 px / 约 115 万像素（原图上限 50 MB）。
- **安全与镜像怪癖**：沙箱内不放凭据且屏蔽内网地址。`apps/sandbox/Dockerfile` 预装办公与中文处理环境，注意点：
  - fontconfig 将常见 Office 中英文字体映射到等宽开源替代字体（如思源字体），确保预览排版可信。
  - `.NET` 项目通过根目录 `Directory.Build.props` 统一编译到 `/opt/dotnet-artifacts`，避免写只读的 `/skills`；`minimax-docx` 预编译在镜像内，升级技能需重建镜像。
  - 沙箱命令执行不继承镜像环境变量，故写入 `/etc/profile.d/orvia-env.sh` 并以 `bash -l` 执行；开机设 `vm.overcommit_memory=1` 防止 Chromium 崩溃。

### 技能

- **通用格式**：采用 Agent Skills（含 `SKILL.md` 的文件夹），无内置技能，管理员可一键安装推荐技能（`recommended.go`）、从 GitHub / skills.sh 安装或内网上传 zip（打包存 `skills` 表）。GitHub 下载走 `codeload.github.com` 以避开 API 60 次/小时限制。
- **中文名片**（`skills.profile`）：仅用于界面展示，模型仍读 `SKILL.md`。非推荐技能在安装同事务投递 `skill_profile` 任务，由默认模型异步生成（仅在名片为空时写入，不覆盖人工编辑）。
- **跨生态兼容**：沙箱软链 `/mnt/skills/public`、`/mnt/user-data/uploads`、`/mnt/user-data/outputs`、`~/.claude/skills`，且工具参数兼容 `file_path`/`content`/`old_string`/`new_string` 等别名。审计通过检测 `view` 或 `bash` 引用 `/skills/<名>/` 统计技能使用。

## 文件与预览

`files.PreviewOf` 按扩展名和大小决定预览方式：`pdf`、`office`（含 > 10 MB 的 xlsx）、`sheet`（≤ 10 MB 的 xlsx）、`image`、`markdown`、`text`、`none`。

- **统一拉取**：前端先查 `GET /api/files/{id}/preview`（`ready` / `pending` / `none`），就绪后从 `/preview/content` 取内容；文本类一律按 `text/plain` 返回以防浏览器执行 `.html` 等脚本。
- **异步生成**：`office` 和 `sheet` 在文件入库时投递 `file_preview` 任务（每 worker 串行，先来后到，结果存 `file_previews`）。同一文件排队或执行期间只有一个任务；用户打开未就绪文件时只在没有任务（例如之前失败放弃了）时补投；失败最多重试 3 次，文件损坏直接标不可预览。积压严重时调大预览队列并发，不做插队。
- **`office` 转换**：通过 `files.Converter` 启动一次性断网临时沙箱用 LibreOffice 转 PDF（表格单工作表整页输出），不复用会话沙箱以免并发冲突；名额在 `sandbox_ephemeral` 占位（4 分钟过期），转换不在任务里等名额（否则等待会耗尽任务时限，超时又不算名额满），无空闲名额时立即延迟 20 秒重试且不计失败。时限只有两层：LibreOffice 命令 150 秒，预览任务 4 分钟兜底开沙箱、传文件等网络步骤。
- **`sheet` 解析**：服务进程内用 excelize 解析为表格 JSON（结构见 `internal/files/preview_sheet.go`）：每表上限 500 行 × 50 列、跳过隐藏表、无缓存公式现场计算（每文件最多 200 个）。超过 10 MB 改走 `office` 以免进程内存飙升。

## 定时任务

- worker 每分钟检查 `next_run_at`（多 worker 时仅一个检查），停机期间错过的任务只补跑一次。
- 定时任务运行中无法交互确认，因此不提供发消息、管理任务和需确认的连接器工具；结果由系统发出，失败仅通知创建人，过程记录在任务专属会话中。

## 登录与授权

所有登录方式统一签发 `web_sessions`（`orvia_sid` cookie），登录页根据 `GET /api/auth/methods` 按固定顺序展示：OIDC → 飞书 → 账号密码。

- **初始管理员**：库中无管理员时登录页仅显示初始化表单；安装口令由 `SECRET_KEY` 派生（各接入层一致、不入库），有管理员后自动失效。OIDC 和飞书自动创建的账号均为普通成员。
- **直接跳转防循环**：仅启用一种单点登录且开启「直接跳转」时自动跳转；携带 `?signedout`、`?error` 或 `/login?local=1` 时不跳转。
- **密码与限流**：密码用 argon2id 哈希，邮箱小写企内唯一；系统始终保证至少存在一名启用且设了密码的管理员（改角色、停用、删密码均校验），作为单点登录故障时的逃生口。失败次数存 `sign_in_failures` 全接入层共享（同邮箱 15 分钟 10 次、同 TCP 对端 IP 100 次，不信任转发头）。
- **飞书关联与合并成员**：一人一成员，能否用飞书工具取决于是否关联飞书，与登录方式无关。未关联飞书的成员在 `/me` 发起关联（`state` 绑定发起人防 CSRF/劫持）；若该飞书账号此前仅由机器人自动建过成员（无密码、无邮箱、非管理员），则由 `signin.MergeMember` 合并数据（冲突令牌保留当前成员的），否则拒绝关联。
- **OIDC 匹配顺序**：回调地址固定为 `/api/auth/oidc/callback`，`state` / `nonce` / PKCE 存加密 cookie（10 分钟有效）。匹配顺序：该身份源 `sub` → 经身份源验证的邮箱（`email_verified`）→ 开启自动加入且域名匹配时新建。未验证邮箱绝不自动关联，防止身份源改邮箱劫持账号。
- **员工授权**：首次调用需本人身份的工具时，引导员工完成 OAuth 授权，令牌加密存库并自动刷新；令牌失效时作废重授，连接器授权可在网页「我的授权」撤销。

## 智能体形象

- **数据与缓存**：角色定义在服务端 `internal/persona/characters/*.json`（调色板、配色 `variants`、像素 `sprites`、锚点 `anchors`），经 `GET /api/personas` 下发，响应带 ETag + `no-cache`（版本升级即生效，未变返回 304）。新建智能体未选形象时由 `persona.Next` 优先按动物种类轮换分配。
- **动作与状态**：前端 `features/persona/rig.ts` 在锚点上叠加动作特效，状态由 `features/chat/conversation/avatarState.ts` 从事件流推导；无 `nose` 锚点的角色不渲染休眠气泡。

## 代码中的内置清单

以下清单随版本发布，直接维护在代码中：

| 清单 | 位置 |
| --- | --- |
| 连接器模板 | `apps/server/internal/connectors/catalog.go` |
| 预设模型与默认参数 | `apps/server/internal/models/catalog.go` |
| 后台推荐技能 | `apps/server/internal/sandbox/recommended.go` |
| 全景资源清单 | `apps/server/internal/atlas/catalog.go` |
| 飞书平台权限与技能分组 | `apps/server/internal/integrations/catalog.go` |
| 飞书工具包与动态 scope | `apps/server/internal/feishu/pack.go` |
| 智能体像素角色 | `apps/server/internal/persona/characters/*.json` |
