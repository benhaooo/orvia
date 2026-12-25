# 发版前的设计改造

正式版之前的一次集中改造。每一步一个 PR，按顺序做，前一步合并后才开始下一步。全部完成后删除本文件，内容已经写进各自负责的文档。

目标：代码变少、变直白，以后加功能不用绕。不为「看起来高级」加抽象。

## 每一步都遵守

- 遵守 [AGENTS.md](../AGENTS.md) 和 [writing.md](writing.md)。本文与 AGENTS.md 冲突时，以 AGENTS.md 为准，并在「进度」里记下来。
- **改表直接改 `00001_init.sql`**，不加新迁移，不写回填。第 1 步把 `00002` 并进 `00001`。
- 改表时另写一份升级脚本给测试服务器用，放在仓库外，不提交。脚本保留成员、智能体、模型、连接器和授权令牌，可以清空会话历史。
- 删掉不再使用的代码、查询、字段、测试和文档，不留兼容分支。
- 同一个 PR 里更新 `docs/database.html`、`docs/development.md`、`docs/project-map.html`、术语表，以及读 Orvia 数据库的 `testenv/seed/orvia_client.py` 和 `testenv/eval/`。
- 每一步补回归测试。涉及登录、停用、合并成员的，补负例测试。
- 员工看到的行为，除了本文写明要变的，都保持不变。
- 做完后在「进度」里写：完成了什么、和本文有什么出入、后面的步骤要注意什么。

## 第 1 步：清理

- **技能独立成包** `internal/skills`：安装、更新、名片、推荐清单、详情、后台接口和后台任务从 `sandbox` 移过去。`sandbox` 只保留「把技能写进沙箱」，向 `skills` 要「这个智能体能用的技能」。前端的技能类型从 `admin/sandbox/types.ts` 移到 `admin/skills/`。
- **删掉从环境变量导入配置**：`LLM_*`、`SANDBOX_*`、`FEISHU_*`，以及 `models.ImportEnv`、`sandbox.ImportEnv`、`importFeishuApp`、`envProtocol`、飞书密钥的环境变量兜底、`config.Edition()`、命令 `orvia ask`。`agent.NewModel` 要求协议和地址都已填好，不再推断。`sandbox_settings` 的那一行由初始化写入，默认模板名仍是 `orvia-sandbox`。README 的快速开始改为：启动后用安装口令建管理员，在后台添加模型。
- **删掉 `tasks.Backfill`** 和对应查询，`next_run_at` 改为 `not null`。
- `00002` 并进 `00001`。

## 第 2 步：只有一个的东西按一个写

表：

| 现在 | 改为 |
| --- | --- |
| `channels` | `feishu_app`：单行表。`app_id`、`secret`（必填）、`edition`、`agent_id`、`enabled` |
| `integration_status` | `feishu_connection`：单行表。保留 `app_id`，换应用时清掉旧的 `last_event_at` |
| `external_identities`（飞书） | `feishu_accounts`：`user_id` 主键、`app_id`、`open_id`、`union_id`，`(app_id, open_id)` 唯一 |
| `external_identities`（OIDC） | `oidc_accounts`：`user_id` 主键、`issuer`、`subject`，`(issuer, subject)` 唯一 |
| `user_tokens` | `feishu_tokens`：`user_id` 主键，不再有 `provider`、`app_id` |
| `identity_providers` | `oidc_provider`：单行表 |
| `conversations.channel_id` | 删除。`external_id` 唯一 |

规则：

- 换飞书应用时，同一事务清空 `feishu_tokens`。
- 收到新应用下的陌生 `open_id` 时，先按 `union_id` 找原来的成员，找到就更新那一行；找不到再按现在的规则处理。
- 改了身份源的 `issuer` 后，旧的 `oidc_accounts` 自然失效，因为匹配时带上 `issuer`。
- 两张账号表一人一行，绑定时一律按 `user_id` 覆盖旧行，否则换身份源或换应用后老成员会撞主键。飞书只在「当前应用下已关联另一个账号」时拒绝。
- 「是否已关联飞书」只看当前应用下的账号。按 `union_id` 找到的成员已停用时，按停用处理。
- 合并成员时，目标成员已有飞书账号行的，先删掉再迁移。
- 加一个测试：从 `pg_constraint` 读出所有引用 `users` 的字段，`MergeMember` 有遗漏就失败。后面几步都要改表，靠它防漏。

代码：

- `feishu.Service` 的方法不再接收应用 ID，直接用当前应用。应用 ID 只在四个入口核对：收到事件、卡片回调、OAuth 的 `state`、交付任务的参数。核对不上时按「应用已更换」处理。
- 长连接只有一个，缓存不再按应用分组，换应用时清空。
- OIDC 的路由去掉身份源 ID。`GET /api/auth/methods` 的结构不变。

## 第 3 步：时间线只算一遍

现在历史由服务端投影，实时事件由浏览器再推导一遍。改为：**服务端决定每一项长什么样、排在哪，浏览器只负责放进去。**

新包 `internal/timeline`（由 `events` 改名并接收 `conversations` 里的条目类型）是唯一定义处：条目类型、构造函数、键、推送。

条目：`user`、`assistant`、`tool`、`confirm`、`files`、`notice`。历史和实时用同一套构造函数，键也相同：

| 条目 | 键 |
| --- | --- |
| `user` | `user-<消息 ID>`（第 4 步之前用 run ID） |
| `assistant` | `text-<run>-<seq>-<n>`，`n` 是同一条模型消息里它前面有几次服务端工具调用。`n` 相同的几段文字合成一条 |
| `tool` | `tool-<run>-<调用 ID>` |
| `confirm` | `confirm-<ID>` |
| `files`、`notice` | `files-<run>`、`notice-<run>` |

实时推送只有五种：

| 类型 | 含义 |
| --- | --- |
| `put` | 放入一项。已有同键的项就原地替换；带 `move` 时移到末尾 |
| `text` | 给某个键的文字追加一段；没有这一项就新建 |
| `run` | run 的状态：发起人、开始时间、结束时间 |
| `outputs` | 正在制作的成品 |
| `title` | 会话标题 |

规则：

- **数据库里已有的项以数据库为准。** 生成快照时，实时缓冲只用来补数据库里还没有的键，这些键的事件要按顺序全部应用（例如整理上下文失败时不写数据库，开始和结束都只在缓冲里）。
- 每条模型消息落库后，经同一个写入队列再推送一次完整的 `assistant` 条目，标为已完成。
- `assistant` 和 `tool` 带 `done`。已完成的项忽略后到的追加和未完成的替换。
- 「工具中断」由浏览器判断：工具没有完成，而它的 run 已经结束。服务端不再另外改写。
- `user` 条目带状态：等待、已取消或无。等待的排在最后；只有这个会话里还有别的 run 在执行时才显示「待处理」，否则显示「思考中」，和现在一样。被处理时，服务端推送一次带 `move` 的 `put`。
- 已取消的消息由浏览器显示「已停止」，不另造条目。
- 停止改为 `POST /api/conversations/{id}/stop`：取消当前成员在这个会话里等待的消息，并停止正在处理他消息的 run。浏览器不再自己算要停哪些 run。

## 第 4 步：员工消息单独一张表

新表 `user_messages`，术语「员工消息」。`messages` 仍是发给模型的对话记录。

| 字段 | 含义 |
| --- | --- |
| `conversation_id`、`user_id` | 都必填。定时任务触发时由系统替创建人写一条 |
| `text` | 员工写的原文。只发了附件时为空字符串 |
| `via` | `web`、`feishu`、`schedule` |
| `feishu_message_id` | 唯一，用来去重，也是机器人回复的对象 |
| `attachments` | 一份列表：`{fileId, name, size, feishu: {kind, key, messageId}}`。飞书附件下载后补上 `fileId` 和 `size` |
| `ui` | 员工在图形控件上改过的值 |
| `status` | `pending`、`accepted`、`cancelled`、`unsupported` |
| `run_id` | 处理它的 run，等待时为 null |
| `after_seq` | 被接收时对话记录已写到的 `seq`，时间线按它排位置 |

`runs` 只记录真正的执行：

- 状态只有 `running`、`succeeded`、`failed`、`aborted`。
- 删除 `prompt`、`source`、`external_message_id`、`merged_into`、`merged_after_seq`。`user_id` 必填。

执行：

- 队列任务的参数是会话 ID，含义是「处理这个会话里等待的消息」。每条消息投递一个，多出来的任务发现没有消息就结束。
- worker 拿到会话锁后，先结束异常遗留的 `running`，再取最早的等待消息，连同同一成员的其他等待消息一起接收。建 run 和接收消息在同一事务。服务正在停止时不再接收。
- 「开始执行」「接收追加的消息」「停止」三种事务都先锁住会话那一行（`for update`），否则停止可能既没赶上取消消息，也没看到刚建的 run。
- 回复途中，每步工具之后接收同一成员新发来的消息，`run_id` 直接指向当前 run。定时任务的 run 不接收。
- run 的 ID 由 worker 先生成并登记取消函数，再提交事务，否则停止通知可能早于登记。
- 给模型看的「（发来了文件：…）」这类说明，在拼提示时生成，不存进 `text`。
- 飞书附件下载后，用 `put` 更新对应的 `user` 条目。没有 `fileId` 的附件（没开「电脑」或还没下载）在网页上只显示名字，不能点。
- 自动起标题读第一条员工消息；只有附件时用附件名。网页消息转发到飞书时同样处理。
- 看不懂的飞书消息存为 `unsupported`，只用来去重。不建 run，不进统计，网页不显示。

时间线按 run 分页。没有 run 的消息（等待、已取消）按发送时间插入；最早一页要带上更早的全部无 run 消息，会话里一个 run 都没有时也要能显示。

随表一起改的两处：

- `conversations.kind` 保留四种取值，它就是「入口」。用带类型的常量定义一次，全景、概览、审计和飞书接入页的统计直接读它，前端标签补齐四种。删除 `runs.EntryOf` 和 SQL 里的重复判断。
- `scheduled_tasks.conversation_id` 改为必填且唯一，由会话反查任务。是不是定时任务，一律看会话的 `kind`。

## 第 5 步：定时任务不绑飞书

- `scheduled_tasks.target` 改为三个字段：`deliver_to`（`web`、`feishu_dm`、`feishu_group`）、`chat_id`、`chat_name`。后两个只在 `feishu_group` 时有值，用约束保证。
- `web` 表示结果只留在任务自己的会话里，不需要关联飞书，不投递交付任务。
- `feishu_dm` 在交付时现查创建人的 `open_id`。
- 删除 `last_run_at`、`last_status`，从任务会话的最近一次 run 得出。
- `runs` 加 `delivery_error`：结果没能送到飞书的原因。定时任务列表据此显示「没送达」。
- 工具 `create_scheduled_task` 的 `deliver_to` 增加 `web`。员工没有关联飞书时，模型用 `web`。
- `Sink` 拆成两个：执行中的实时输出、结束时的交付。去掉只为凑接口的空方法。

## 第 6 步：飞书工具不再伪装成连接器

- `internal/tools` 里，可以单独勾选的工具（通用工具和飞书工具）每个一份定义：名称、中文名、给管理员看的说明、所属分组、是否只读、是否需要确认、能否用于定时任务、是否需要「电脑」、飞书权限、构建函数。其他地方不再有这些工具的清单，例如 `feishu.Pack`、`unattendedExcluded`、`integrations.Skills`。
- `connectors` 只放 MCP 服务。删除 `kind`、`auth = 'platform'`、`SyncPacks`、`IsPack` 和所有相关特判。
- 新表 `tool_settings(tool, enabled, note)`：管理员对飞书工具的设置，没有行就用默认值。`feishu_app` 加 `instructions`，null 表示用默认说明。「某个飞书工具开着没有」只有一个查询函数，执行、文件页、个人页和授权范围共用。
- 飞书工具的开关、补充说明、权限、各智能体的启用情况，合并到「接入 → 飞书」的一个页面。「连接器」列表里仍显示飞书，点进去就是这个页面。
- `save_to_feishu` 变成普通的飞书工具：沙箱只提供「读取一个成品」，不再认识飞书。沙箱可用时才提供给模型。
- 首次接入飞书时，仍为负责回复的智能体打开只读的飞书工具。

## 第 7 步：工具自带说明，智能体的能力分开存

- `agent.Tool` 自带中文名、类别和摘要函数。run 里显示工具用它自己的信息，不再另外查表。沙箱的工具留在 `sandbox` 里，自己填这些信息。联网搜索和整理上下文不在工具列表里，单独给出它们的信息。
- 类别在 `tooldesc` 里增加 `run`（执行命令）、`schedule`（定时任务）、`deliver`（交付文件）。只增加，不改已有的。
- 摘要由服务端生成。时间线的 `tool` 条目去掉 `args`，前端删掉按工具名写的图标、摘要和头像动作。
- `agents` 增加 `computer_enabled`、`web_search`、`visuals` 三个布尔字段，它们不再出现在工具列表里。
- `agents.tools` 改为关联表 `agent_tools(agent_id, tool, connector_id)`。删除连接器时级联删除。接口仍然收发工具名数组。
- 临时关闭的连接器工具在保存智能体时保留，重新打开后照常可用。智能体编辑页提交前的过滤一并去掉。
- `audit_logs` 增加 `label`、`summary`、`connector_id`。连接器统计用 `connector_id`；审计按飞书筛选时，用工具定义里的飞书工具名。
- 全景的资源由工具定义得出，电脑和联网搜索看智能体的字段。只有「还没有的能力」是手写清单。
- 删除时间线里 `ToolMeta` 缺失时的兜底。

## 第 8 步：统一处理确认和授权

确认：

- 工具分两段：先准备（检查参数、查收件人，可能报错或缺授权），返回「要确认什么」和「同意后做什么」；再由执行循环统一询问。
- 同一批里相邻的需要确认的调用合成一张卡片，一次同意或拒绝，共用一个 10 分钟上限。中间隔着其他需要串行的调用时分成两张，保住先后顺序；只读调用不受影响，照常并发。准备阶段出错的调用直接返回错误，不进卡片。
- `pending_actions` 改为 `confirmations`，一行是一张卡片，`items` 里是每个调用的标题、内容、执行结果，并记下所属模型消息的 `seq`，时间线按它排位置。

授权：

- 工具返回「缺少本人授权」时，执行循环结束这次回复，不再交给模型继续。最后一段文字由系统写：需要先授权哪个系统，网页和飞书私聊附上链接，群聊说明已私聊发送卡片。
- 定时任务遇到时，run 记为失败，创建人收到授权卡片。
- `runs` 加 `blocked_on`。授权成功后，如果会话的最后一次 run 正是因此停下，且在 30 分钟内，系统自动补一条 `via = 'authorization'` 的员工消息，让智能体接着回答。用带条件的更新清空 `blocked_on`，抢到的才补；并核对授权人就是那次 run 的成员、状态为 `active`、会话里没有等待的消息。只关联飞书、没有授权工具权限时不触发。
- 这条消息没有飞书消息 ID，机器人改为回复被中断的那次提问。
- 两张令牌表保留。加锁、刷新、失败后删除、发卡片的冷却时间，合成一份代码。

## 第 9 步：谁能加入只有一条规则

- 「自动加入」「允许的邮箱域名」从身份源移到 `deployment`，默认允许自动加入。OIDC、飞书登录、飞书消息用同一个判断函数。
- 设了域名限制时，飞书不能自动建成员，因为飞书不提供验证过的邮箱。
- 不能自动建成员时，机器人回复一张卡片：已有账号的去个人页面关联飞书，没有的联系管理员。
- 因为邮箱没有验证而不能加入时，单独提示「邮箱还没验证」。没有设域名限制时，未验证的邮箱照常忽略，不拦人。
- 飞书网页登录被拒时，说明原因，并引导去登录后关联飞书。
- 合并成员的代码保留。

## 第 10 步：收尾

- 部署到测试服务器，跑评测并和改造前对比。
- 核对文档，删除本文件。

## 进度

### 第 1 步：清理（已完成）

本节列出的都已完成。和本文的出入：

- **接口协议只定义一次。** `agent` 里原来另有一组协议名（例如 `anthropic-messages`），现在和 `model_services.api` 用同一组值：`openai`、`anthropic`、`google`。`messages.data` 的 `api` 也随之改变，升级脚本会改写已有的消息。
- **`sandbox_settings` 的那一行写在 `00001_init.sql` 里**，不由启动时的初始化写入。表建好时这一行就在，测试也不用另外准备。
- **技能包的名片生成函数改为必填**，删掉「没有配置模型」的分支。没有默认模型时，统一由 `models` 返回错误。

后面的步骤要注意：

- 第 2 步：`channels.secret` 在表里仍可为空，但代码只会写入有密钥的应用。`feishu_app.secret` 可以直接设为必填，并删掉接口里的 `hasSecret`。飞书版本只来自数据库，常量是 `feishu.EditionFeishu` 和 `feishu.EditionLark`。
- 第 2 步：`feishu.NewService` 不再接收配置，`integrations.New` 只接收公网地址。
- 第 5 步：`scheduled_tasks.next_run_at` 已是必填，测试里插入任务时要写它。
- 第 6 步：沙箱用 `skills.Service.ForAgent` 取智能体能用的技能，参数是 `agents.skills` 的原值，`runs` 不再解析它。

### 第 2 步：只有一个的东西按一个写（已完成）

和本文的出入：

- **`feishu_accounts.union_id` 也加了唯一索引**，因为要靠它找回原来的成员，同一个 `union_id` 不能对应两个人。
- **关联时，如果飞书账号对应的成员已停用，也拒绝。** 以前会把停用的成员合并过来。
- **合并成员时，飞书令牌跟着飞书账号走**，以并入的成员为准。以前保留目标成员的令牌，但一人一行之后，那个令牌属于已删掉的账号。
- **`runs.source` 的 `appId` 已经删掉**，没有代码再读它。飞书接入页的「近 7 天」统计因此不再按应用区分。回复的交付任务仍带应用 ID，取的是发占位卡片时的应用。
- **交付任务发现应用已更换时**，回复直接放弃。定时任务的结果也不发，但创建人已关联新应用时会收到「结果没能发到…」。以前创建人也收不到。
- **改了 `issuer` 时必须重新填写 Client Secret**，和模型服务改地址的规则一致，因为密钥只能发给它所属的地址。这条由 `SaveOIDCProvider` 的条件保证，同时修改也不会错配。
- **接口也按一个写**：`GET /api/admin/sign-in` 返回 `oidc`（对象或 `null`），保存和删除用 `PUT`、`DELETE /api/admin/sign-in/oidc`；`GET /api/me/account` 的 `sso` 是一个名字或 `null`；成员列表用 `feishu`、`sso` 两个布尔值代替 `signIns`。
- 通知频道 `orvia_channels` 改名为 `orvia_feishu_app`，术语「渠道」改为「飞书应用」。

后面的步骤要注意：

- 每一步：新表的字段引用 `users` 时，要在 `signin.MergeMember` 里迁移，并在 `TestMergeMovesEveryReference` 里造一行数据，否则测试失败。
- 第 4 步：`feishu.MemberFor` 是飞书消息和飞书登录共用的「找到或新建成员」。`tools.Context` 用 `FeishuOpenID` 代替原来的 `Feishu`，空表示没有关联。
- 写 `feishu_accounts`、`feishu_tokens` 都要经过 `feishu.inApp`，它在同一事务里锁住当前应用。改这两张表的步骤要守住这一点。
- 第 5 步：`tasks.Target` 仍有 `appId`，只用来在交付时核对，换应用后旧任务仍要重建。改成新字段后可以删掉它。
- 第 5 步：定时任务的失败通知现在按任务目标的应用核对，但收件人 `ownerOpenId` 是执行时查到的，两者可能属于不同应用。改成交付时现查创建人的 `open_id` 后，这个问题消失。
- 第 6 步：`feishu_app` 已经是单行表，直接加 `instructions`。
- 第 8 步：飞书授权卡片的冷却时间存在 `feishu.appState` 里，换应用时随它一起清空。
- 第 9 步：能不能自动建成员，飞书在 `feishu.memberFor` 里判断，OIDC 在 `signin.memberFor` 里判断。

### 第 3 步：时间线只算一遍（已完成）

和本文的出入：

- **锁会话行用 `for no key update`，不用 `for update`。** 插入消息和推送时，外键检查要锁会话行，`for update` 会挡住它们。推送又要先拿咨询锁，两边会互相等待。
- **快照里不放还没开始的工具。** 模型一次要用几个工具时，数据库里已经有全部调用，但网页只收到了开始的那几个。放进去的话，后面的确认卡片会排错位置。以前刷新后，没开始的工具也显示成执行中。
- **快照补的项放回推送时的位置**，不是一律接在末尾。例如整理上下文失败后，中途刷新仍排在原处。
- **确认卡片仍排在发起它的工具后面。** 只读又需要确认的工具可以并发，这时卡片和工具的先后在刷新前后可能不同。界面把卡片和步骤分开显示，看不出差别。第 8 步合成一张卡片后，这种情况消失。
- **正在制作的成品只有一份列表**，不按 run 分。同一会话同时只有一个 run，已取消的消息也不再推送 `run`。
- **联网搜索的时长存进消息**（`serverToolResult.durationMs`）。以前没有存，刷新后总是显示 1 秒。
- **还在准备时停止，run 记为 `aborted`。** 以前记为失败，员工看到「这次回复失败了」。
- 事件（`events`）改称「推送」（`timeline.Push`），表名 `live_events` 不变。

后面的步骤要注意：

- 推送规则有 Go（`timeline.Apply`）和网页（`features/chat/timeline.ts`）两份实现，用同一份用例测试：`internal/timeline/testdata/apply.json`。改规则时先改用例。
- `TestPushesAndSnapshotsAgree` 用假的模型、连接器和沙箱真实执行一个 run。改执行流程或条目后，把新情况加进它的脚本。
- 第 4 步：员工消息的条目只由 `timeline.NewUser` 生成，状态变化只由 `timeline.EmitUser` 推送，都接收 `runs` 行，改为接收 `user_messages` 行即可。网页不用改：`runId` 已经是「处理它的 run」，等待和已取消时为 null。
- 第 4 步：在事务里直接推送的内容（例如并入的消息）不经过 `WebSink` 的队列，之前要先调 `WebSink.Flush`，否则会排到前面的文字和工具之前。
- 第 4 步：`unsupported` 的消息现在仍显示在历史里（`runId` 为 null），由 `record.messageOnly` 生成。
- 第 7 步：`timeline.Tool` 去掉 `args`；`ToolMeta` 缺失时现在显示为空，不再查工具表，可以改为必填。
- 第 8 步：卡片的位置由 `timeline.AnchorConfirm` 决定。推送时卡片总在末尾，历史里的位置要和它一致。

### 第 4 步：员工消息单独一张表（已完成）

和本文的出入：

- **`user_messages` 多一列 `user_name`**，存发言时的姓名。原来存在 `runs.source` 里，成员改名后历史不变，这个行为保留。
- **`runs` 只留 `started_at`，删掉 `created_at`**。run 建好就开始执行，两个时间总是相同。
- **没能建成 run 时，消息继续等待，由任务重试**。以前会直接记为失败，因为消息和 run 是同一行。
- **执行任务不再限制只试 2 次**，用 River 的默认值。重试是安全的：已经开始的 run 不会再执行，只会被标为中断。
- **`Worker.Recover` 也给有等待消息的会话投递任务**，不只是停在 `running` 的。任务被丢弃或迟迟没有重新派发时，重启就能接上。
- **推送的规则改了一条**：新的一项放在它那个 run 的最后一项后面，不再一律放到末尾。群聊里别人等待或取消的消息不会夹在回复中间，推送和快照的列表才能逐项相同。`blocks.ts` 里对应的调整随之删掉。
- **引用别人的文件提问、又没写字时**，给模型的说明统一为「（发来了文件：…）」。以前另有「请看我回复的这个文件」「发来了一张图片」两种写法。网页上不再显示这类说明，改为显示附件的名字。
- **`timeline.Fill` 的插入位置只前进不后退**（第 3 步的问题）。以前并发的工具里有一个要确认时，刷新后，正在写的文字会排到后面的工具之前。
- 接口里的 `bySource`、审计的 `source` 改名为 `byEntry`、`entry`，取值就是会话的 `kind`。

后面的步骤要注意：

- 会话入口、消息的来源和状态、附件和控件值的结构都在 `internal/chat`。附件里飞书的下载位置由 `runs` 包自己的 `attachment` 读写，不进 `chat`，也不发给网页。
- 第 5 步：任务由会话反查（`tasks.Service.OfConversation`）。`runs.taskInfo` 里的创建人就是 run 的发起人，拆 `Sink` 时可以合并。`last_run_at`、`last_status` 可以从 `runs` 按 `conversation_id` 取最近一行，索引 `runs_conversation` 已经够用。
- 第 8 步：`via = 'authorization'` 加到 `chat.Via`。补消息和发消息一样，要在同一事务里写入 `user_messages`、推送、投递任务（见 `runs.Enqueuer.wait` 和 `tasks.Service.trigger`）。
- 第 8 步：机器人回复的对象由 `Worker.prepare` 从 run 的第一条消息取。没有飞书消息 ID 的补充消息，要改为取被中断的那次提问。

### 第 5 步：定时任务不绑飞书（已完成）

和本文的出入：

- **`Sink` 只剩执行中的实时输出**（`Event`、`Show`、`Update`、`Drain`），结束时的交付是一个函数 `Worker.deliver`，没有另设接口。因为交付只有飞书回复和定时任务两种，各自只是往队列里放一个任务。`Start` 只有飞书卡片需要，不在接口里。
- **定时任务的 run 没有写出结果时，run 记为失败**（「没有得到结果」）。以前 run 记为成功，只有任务的 `last_status` 是失败。去掉 `last_status` 后，不这样改就看不到失败。
- **停止的定时任务在列表里显示「已停止」**，以前显示「失败」。正在执行的显示「正在执行」。任务列表每 5 秒刷新一次。
- **`runs.delivery_error` 是写给员工看的原因**，原始错误只在日志里。
- **选了 `web` 的任务失败时不发飞书通知**，即使创建人关联了飞书，因为它没有交付任务。他在任务列表里看到失败状态。
- `task_result` 的参数只有 run、会话、文字、成品和失败原因，其余都在交付时现查。交付时不再核对应用 ID，所以换应用后，群聊的任务只要新机器人在群里就继续能用，不用重建。
- run 的状态 `runs.Status` 移到 `internal/chat`，改名为 `chat.RunStatus`，因为 `tasks` 和 `tools` 也要用它，而 `runs` 引用了这两个包。

后面的步骤要注意：

- 第 7 步：可视化表达仍只用在网页对话，`web` 的定时任务也没有打开。
- 第 8 步：定时任务的 run 因为缺授权而失败时，经 `Worker.deliver` 走现有的失败通知；`web` 的任务没有交付任务，授权卡片要另外发。

### 第 6 步：飞书工具不再伪装成连接器（已完成）

和本文的出入：

- **给模型的顺序**：通用工具、飞书工具、连接器、电脑，前两类按定义的先后。以前飞书和连接器一起按创建时间排，飞书内部按名称排，通用工具按智能体保存的先后。`save_to_feishu` 以前排在电脑的工具后面，现在和其他飞书工具在一起。升级后每个会话的提示词缓存失效一次。
- **「能不能用于定时任务」写成 `Attended`**（需要有人在对话）。是不是定时任务看 `tools.Context.Kind`，`connectors.ForRun` 不再另收参数。
- **没有接入飞书时，接入页不显示「工具」页签**，因为使用说明存在 `feishu_app` 里。要开通的权限仍在「接入指南」里列出。
- **开关立即生效**，补充说明和使用说明各有自己的保存按钮。每个飞书工具单独保存：`PUT /api/admin/integrations/feishu/tools/{name}`；使用说明用 `PUT …/feishu/instructions`，和默认内容相同时存 null。
- **`feishu`、`files`、`signin` 不能依赖 `tools`**（会循环），「存到云空间开着没有」和授权范围由 `main` 传函数进去，背后都是 `tools.FeishuTools`。
- **标识 `feishu` 不再保留**，可以用在普通连接器上，因为飞书工具没有前缀，不会撞名。
- **概览的「连接器使用」不再有飞书**，飞书工具的次数在「工具」一栏和接入页里看。
- **审计按飞书筛选**用 `GET /api/admin/audit?feishu=1`，包括已经关掉的工具。

后面的步骤要注意：

- 第 7 步：`Definition` 里已经有中文名、说明和 `tooldesc.Desc`，构建时由 `Definition.tool` 填进 `agent.Tool`，把类别和摘要也在这里填即可。通用工具除联网搜索外还没有填 `Desc`。
- 第 7 步：`computer`、`web_search`、`visuals` 现在是没有 `build` 的定义，只当开关用。改成 `agents` 的字段后，从 `tools.General` 里删掉，`build` 就总是有值。
- 第 7 步：`agents.tools` 改成关联表时，要改 `GiveToolsUnlessAny`（首次接入飞书）和 `RemoveToolsFromAgents`（删除连接器）。
- 第 7 步：全景的资源清单（`atlas/catalog.go`）仍然手写飞书工具名，这一步只补上了 `save_to_feishu`。可以改用 `Definition.Group`。
- 第 8 步：`Definition.Confirm` 只用来告诉管理员，真正询问的代码仍在各个工具里。改成先准备、再由执行循环询问时，以它为准即可。

### 第 7 步：工具自带说明，智能体的能力分开存（已完成）

和本文的出入：

- **展示信息由执行循环算好**（`agent.ToolMeta`），随调用存进消息，审计、推送和飞书卡片都用这一份。`runs` 不再有查名称的函数。
- **时间线的 `tool` 条目也去掉了 `name`**，因为网页不再认识工具名。
- **没有声明类别的连接器工具，在服务端猜一次类别**（`connectors.guessKind`）：只读的算搜索，其余沿用原来按动词的猜法。图标因此也跟着变，以前这些工具都显示放大镜。没有去掉猜测，因为多数现成的 MCP 服务都不声明类别，去掉后形象只会「思考」。
- **图标只按类别选，几个工具的图标有变化**：读取聊天记录改为文档，列出群聊改为搜索，写文件和修改文件改为铅笔，存到云空间改为回形针。`current_time` 的类别用 `schedule`，图标仍是时钟。
- **`Definition.ReadOnly` 换成 `Default`**（默认勾选）。首次安装、首次接入飞书、管理员新建智能体都用它，不再有默认工具的清单。所以新建智能体时，默认勾上当前时间和三个定时任务工具，接入飞书后再加四个只读的飞书工具；以前写死为当前时间、搜索文档和读取文档。
- **飞书工具的分组（`Group`）就是全景里的资源**，所以飞书从「飞书文档」「飞书消息」两个变成「飞书文档」「飞书群聊与消息」「飞书云空间」三个。
- **服务端已下线的连接器工具也保留**在 `agent_tools` 里，和临时关闭的一样处理，少一种情况。工具恢复后照常可用。
- **「联网搜索」和「可视化表达」两行的文字写在智能体编辑页里**，因为它们是智能体的字段，不在工具目录里。
- **审计筛选的参数**：`tool`、`feishu=1`、`computer=1`、`connector=<连接器 ID>`，最多用一个，审计页的网址用同样的参数。`computer=1` 是新的：以前选「电脑」永远没有结果。工具没有摘要时，审计页显示参数。
- **联网搜索和可视化表达的提示词移到 `runs`**，`tools` 只剩工具。

顺带修好第 6 步的两个问题：

- 停用飞书接入后，智能体不再拿到飞书工具和使用说明。智能体编辑页把飞书标为「已停用」，全景显示为「可接入」。全景对停用的连接器也一样处理。
- 保存一个飞书工具的设置时，只改请求里给出的字段，几乎同时改开关和补充说明不会互相覆盖。

后面的步骤要注意：

- 第 8 步：执行工具时，调用块的 `agent.Block.Meta` 已经填好名称、摘要和连接器，确认卡片的标题可以直接用 `Meta.Label`。审计从 `agent.Message.Call` 取这次调用，它只在内存里。
- 第 8 步：新增 `via = 'authorization'` 等取值时，网页的类型在 `chat/types.ts`；工具的类别也在那里（`ToolKind`）。
- 智能体的工具仍然整份保存。两个管理员同时改同一个智能体的工具时，后保存的覆盖先保存的，和其他配置一样。

### 第 9 步：谁能加入只有一条规则（已完成）

本节列出的都已完成。和本文的出入：

- **飞书网页登录失败改为跳回 `/login?error=…`**（含被加入规则拒绝、停用成员和取消登录），与 OIDC 登录保持一致，复用登录页的错误提示样式，员工可直接改用其他登录方式再去 `/me` 关联飞书。
- **机器人回复「先关联你的账号」卡片时用消息 ID 作 `uuid` 去重**（超 50 字符时取 SHA-256 前 50 位十六进制），避免飞书重复投递同一条消息时刷屏。

后面的步骤要注意：

- 测试构造 `feishu.MemberFor`、`feishu.UserAuth.Complete` 或 `runs.Enqueuer.EnqueueFeishu` 时，库里需要有 `deployment` 行（已更新 `feishu` 测试夹具）。
- 第 4 步改造 `EnqueueFeishu` 时保留 `feishu.JoinDeniedError` 分支和 `LinkAccountCard` 去重回复。
