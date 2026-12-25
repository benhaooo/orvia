-- +goose Up

-- 一个部署对应一家企业，企业级设置只有这一行（初始化时写入）。
create table deployment (
    id boolean primary key default true check (id),
    name text not null,
    created_at timestamptz not null default now(),
    member_password_login boolean not null default true,
    -- 仅当恰好配置了唯一一种单点登录或 IM 登录方式时生效。
    sso_auto_redirect boolean not null default false,
    -- 由 SECRET_KEY 算出的校验值，不能反推出密钥；首次启动时写入，之后启动时用它发现换错的密钥。
    secret_key_check text,
    -- 没有对应成员的人首次登录或给机器人发消息时，是否自动建成员。
    auto_join boolean not null default true,
    -- 允许自动加入的邮箱域名（小写，空数组表示不限制）；飞书不提供验证过的邮箱，设了域名时飞书不能自动建成员。
    allowed_domains text[] not null default '{}'
);

create table users (
    id uuid primary key default gen_random_uuid(),
    name text not null,
    avatar_url text,
    -- active | disabled
    status text not null default 'active',
    created_at timestamptz not null default now(),
    -- member | admin。管理员只能由首次初始化向导或现有管理员授予。
    role text not null default 'member',
    email text,
    -- PHC 格式的 argon2id 哈希（$argon2id$v=19$m=…,t=…,p=…$salt$hash）；null 表示未启用密码登录。
    password_hash text
);
create unique index users_email on users (lower(email)) where email is not null;

-- 模型服务的密钥只发给该服务的 base_url；智能体只引用模型。
create table model_services (
    id uuid primary key default gen_random_uuid(),
    name text not null,
    -- 预设标识（internal/models/catalog.go）：deepseek | openai | anthropic | google | qwen | doubao | custom。决定各家接口的特殊处理。
    provider text not null,
    -- 接口协议：openai | anthropic | google
    api text not null,
    base_url text not null,
    -- crypto.Box 加密的密钥。null 表示该服务不需要密钥。
    credential text,
    enabled boolean not null default true,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    unique (name)
);

create table models (
    id uuid primary key default gen_random_uuid(),
    service_id uuid not null references model_services(id) on delete restrict,
    name text not null,
    -- 发给服务商的模型名。
    model text not null,
    vision boolean not null default false,
    -- 以下三项为 null 时分别按 128000、200000、8192 token。
    context_window integer,
    compact_limit integer,
    max_output integer,
    -- 单价，美元 / 百万 token：{"input","output","cacheRead","cacheWrite"}。null 表示不计费用。
    price jsonb,
    is_default boolean not null default false,
    enabled boolean not null default true,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    unique (service_id, model)
);
create unique index models_one_default on models ((true)) where is_default;

create table agents (
    id uuid primary key default gen_random_uuid(),
    name text not null,
    description text not null default '',
    system_prompt text not null,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    -- 允许使用的技能名列表；null 表示可使用所有已启用技能。
    skills jsonb,
    -- 三项能力。它们不是工具；勾选的工具在 agent_tools。
    computer_enabled boolean not null default false,
    web_search boolean not null default false,
    visuals boolean not null default false,
    -- 电脑的规格和网络：{spec, network, allowDomains}；字段为空或 null 时沿用沙箱默认配置。
    computer jsonb,
    max_turns integer not null default 60,
    -- 形象：引用角色库（internal/persona/characters）中的像素角色及配色，如 {"character": "cat", "variant": "orange"}。
    persona jsonb not null,
    -- null 表示使用默认模型。
    model_id uuid references models(id) on delete restrict
);

-- 企业接入的飞书应用，只有这一行；没有行表示还没接入。
create table feishu_app (
    id boolean primary key default true check (id),
    app_id text not null,
    -- crypto.Box 加密的 App Secret。
    secret text not null,
    -- feishu（国内版）| lark（国际版）
    edition text not null,
    -- 回复飞书消息的智能体。
    agent_id uuid not null references agents(id),
    enabled boolean not null default true,
    -- 给模型的飞书工具使用说明；null 表示用默认说明（tools.FeishuInstructions）。
    instructions text,
    updated_at timestamptz not null default now()
);

-- 管理员对飞书工具的设置；没有行时用默认值：启用，没有补充说明。
create table tool_settings (
    -- 工具名，取值见 internal/tools 的定义。
    tool text primary key,
    enabled boolean not null,
    -- 补充说明，接在工具说明后面给模型看。
    note text not null
);

-- 飞书长连接的健康状态，只有这一行，任意进程都能读取。
create table feishu_connection (
    id boolean primary key default true check (id),
    -- 状态属于哪个应用；和 feishu_app.app_id 不同时，视为还没有连接。
    app_id text not null,
    -- idle | connecting | connected | reconnecting | failed
    state text not null,
    error text,
    -- 接入层持有连接期间每 30 秒刷新一次；超过 90 秒未更新即视为无连接。
    updated_at timestamptz not null default now(),
    -- 当前应用最近一次收到事件的时间；换应用时清空。
    last_event_at timestamptz
);

create table conversations (
    id uuid primary key default gen_random_uuid(),
    agent_id uuid not null references agents(id),
    -- 入口：web | feishu_p2p | feishu_group | scheduled
    kind text not null,
    -- 飞书会话的 chat_id；其他会话为 null。
    external_id text,
    title text,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    user_id uuid references users(id),
    deleted_at timestamptz,
    -- 图片水位线：seq 小于它的消息，图片在发给模型前替换为占位文本；messages.data 中的原图不改。只前移（见 internal/agent 的 trimImages）。
    image_pruned_before_seq integer not null default 0
);
create unique index conversations_external on conversations (external_id);
create index conversations_user on conversations (user_id, updated_at);

-- 智能体的一次执行：处理一名成员的一条或几条消息，到给出回复为止。
create table runs (
    id uuid primary key default gen_random_uuid(),
    conversation_id uuid not null references conversations(id),
    agent_id uuid not null references agents(id),
    user_id uuid not null references users(id),
    -- running | succeeded | failed | aborted
    status text not null,
    -- 内部错误，只给管理员排查。
    error text,
    -- 员工看到的失败提示。
    user_error text,
    -- 回复或结果没能送到飞书的原因，写给员工看。null 表示没有出错。
    delivery_error text,
    -- 因为缺少本人授权而停下时，还缺哪些：连接器的 ID，或 feishu。授权一个去掉一个，都授权后变成 null。
    -- null 表示不是因为授权停下的，或已经都授权了。
    blocked_on text[],
    usage jsonb,
    started_at timestamptz not null default now(),
    finished_at timestamptz
);
create index runs_conversation on runs (conversation_id, started_at, id);
create unique index runs_one_running_per_conversation on runs (conversation_id) where status = 'running';

-- 员工消息：员工说的每一句话。先等待，再由 worker 交给一个 run 处理。发给模型的内容在 messages 里。
-- 和 runs、messages 一样，是会话历史的一部分，长期保留，不清理。
create table user_messages (
    id uuid primary key default gen_random_uuid(),
    conversation_id uuid not null references conversations(id),
    -- 定时任务触发时，由系统替创建人写一条。
    user_id uuid not null references users(id),
    -- 发言时的姓名，改名后历史消息不变。
    user_name text not null,
    -- 员工写的原文。只发了附件时为空字符串。
    text text not null,
    -- web | feishu | schedule | authorization（授权之后，系统替他说的「请继续」）
    via text not null,
    -- 这句话在飞书里的消息 ID：机器人回复它，重复投递时靠它去重。
    feishu_message_id text unique,
    -- [{fileId, name, size, feishu: {kind, key, messageId}}]。只有飞书附件带 feishu，下载后才有 fileId 和 size。
    attachments jsonb not null default '[]',
    -- 员工在图形控件上改过的值：[{values, shown}]。只给模型看。
    ui jsonb not null default '[]',
    -- pending | accepted | cancelled | unsupported
    status text not null default 'pending',
    -- 处理它的 run。
    run_id uuid references runs(id),
    -- 交给 run 时，messages 已写到的 seq。时间线按它排位置。
    after_seq integer,
    created_at timestamptz not null default now(),
    constraint user_messages_run check (num_nulls(run_id, after_seq) = case status when 'accepted' then 0 else 2 end)
);
create index user_messages_conversation on user_messages (conversation_id, created_at, id);
create index user_messages_run_id on user_messages (run_id);

-- 对话记录：发给模型的内容，和模型、工具返回的内容。员工的原话在 user_messages 里。
-- 只追加，不改写：清理旧图片靠 conversations.image_pruned_before_seq。
create table messages (
    id uuid primary key default gen_random_uuid(),
    conversation_id uuid not null references conversations(id),
    run_id uuid references runs(id),
    seq integer not null,
    role text not null,
    user_id uuid references users(id),
    -- 结构见 internal/agent/message.go。
    data jsonb not null,
    created_at timestamptz not null default now()
);
create unique index messages_seq on messages (conversation_id, seq);
create index messages_run_seq on messages (run_id, seq);

-- 成员关联的飞书账号，一人一行。
create table feishu_accounts (
    user_id uuid primary key references users(id),
    -- open_id 只在这个应用里有效。应用换掉后，这一行等本人再发消息、登录或关联时，按 union_id 找到并更新。
    app_id text not null,
    open_id text not null,
    -- 换应用也不变。飞书没有提供时为 null。
    union_id text
);
create unique index feishu_accounts_open_id on feishu_accounts (app_id, open_id);
create unique index feishu_accounts_union_id on feishu_accounts (union_id);

-- 成员授权 Orvia 使用飞书身份的令牌，只对当前应用有效；换应用时清空。
create table feishu_tokens (
    user_id uuid primary key references users(id),
    access_token text not null,
    refresh_token text,
    expires_at timestamptz not null,
    refresh_expires_at timestamptz,
    scope text not null default '',
    updated_at timestamptz not null default now()
);

-- 成员关联的单点登录账号，一人一行。登录时连同 issuer 一起匹配，所以换身份源后旧行自然失效。
create table oidc_accounts (
    user_id uuid primary key references users(id),
    issuer text not null,
    subject text not null
);
create unique index oidc_accounts_subject on oidc_accounts (issuer, subject);

-- 确认卡片：有副作用的工具执行前，请 run 的发起人同意。模型同时要做的几件事合成一张，一起同意或拒绝。
-- 和 runs 一样，是会话历史的一部分，长期保留，不清理。
create table confirmations (
    id uuid primary key default gen_random_uuid(),
    run_id uuid not null references runs(id),
    -- 问的时候，最后一个已经开始的工具调用。时间线把卡片排在它后面。
    after_call_id text not null,
    -- 每个调用一项，按模型给出的顺序：[{callId, title, body, status, detail}]。执行之后才有 status（done | failed）和 detail。
    items jsonb not null,
    -- pending | confirmed | cancelled | expired；同意后全部执行完变成 done，有一项失败就是 failed。
    status text not null default 'pending',
    created_at timestamptz not null default now(),
    decided_at timestamptz
);
create index confirmations_run on confirmations (run_id, created_at);

create table web_sessions (
    id uuid primary key default gen_random_uuid(),
    user_id uuid not null references users(id),
    token_hash text not null unique,
    expires_at timestamptz not null,
    created_at timestamptz not null default now()
);

create unlogged table live_events (
    id bigserial primary key,
    conversation_id uuid not null references conversations(id),
    -- 生成快照时按它读取。不属于任何 run 时为 null，例如消息还在等待。
    run_id uuid,
    -- put | text | run | outputs | title，data 的结构见 internal/timeline/push.go。
    type text not null,
    data jsonb not null,
    created_at timestamptz not null default now()
);
comment on table live_events is '在线推送缓冲不写 WAL。重启后缓冲丢失时，从业务表恢复时间线。worker 每小时清理 1 小时前的记录。';
create index live_events_conversation on live_events (conversation_id, id);
create index live_events_created_at on live_events (created_at);

create table scheduled_tasks (
    id uuid primary key default gen_random_uuid(),
    user_id uuid not null references users(id),
    agent_id uuid not null references agents(id),
    name text not null,
    prompt text not null,
    cron text not null,
    timezone text not null default 'Asia/Shanghai',
    -- 结果总会留在任务的会话里，另外还发到哪：web（不发）| feishu_dm（创建人的飞书私聊）| feishu_group（飞书群聊）。
    deliver_to text not null,
    -- 发到哪个群，和它在创建任务时的名字。只有 feishu_group 有值。
    chat_id text,
    chat_name text,
    enabled boolean not null default true,
    -- 每个任务有自己的会话，触发记录都在里面。
    conversation_id uuid not null unique references conversations(id),
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    deleted_at timestamptz,
    -- 调度器轮询该列找到期任务。
    next_run_at timestamptz not null,
    constraint scheduled_tasks_chat check (num_nulls(chat_id, chat_name) = case deliver_to when 'feishu_group' then 0 else 2 end)
);
create index scheduled_tasks_user on scheduled_tasks (user_id);
create index scheduled_tasks_due on scheduled_tasks (next_run_at) where enabled and deleted_at is null;

create table connectors (
    id uuid primary key default gen_random_uuid(),
    -- 模型可见工具名的前缀（slug__tool），创建后不可更改。
    slug text not null,
    name text not null,
    description text not null default '',
    template text,
    url text not null,
    -- auto | streamable | sse
    transport text not null default 'auto',
    -- none | shared | user_oauth | identity
    auth text not null default 'none',
    -- crypto.Box 加密的 JSON：共享请求头、OAuth 客户端密钥或身份签名密钥。
    credential text,
    -- OAuth 端点与 client_id（通过自动发现、动态注册或手动填写获取）。
    oauth jsonb,
    instructions text not null default '',
    timeout_seconds integer not null default 60,
    enabled boolean not null default true,
    -- unknown | ok | error
    status text not null default 'unknown',
    status_detail text,
    checked_at timestamptz,
    -- 每日巡检借用谁的授权（用于成员个人授权的连接器）。
    checked_by uuid references users(id),
    tools_changed boolean not null default false,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    -- 管理员选的图标链接；null 时显示模板默认图标。
    icon_url text
);
create unique index connectors_slug on connectors (slug);

create table connector_tools (
    connector_id uuid not null references connectors(id) on delete cascade,
    -- MCP 服务端上的原始工具名。
    name text not null,
    -- 模型可见且智能体实际保存的工具名：slug__name。
    key text not null,
    title text not null default '',
    description text not null default '',
    input_schema jsonb not null default '{"type":"object"}',
    read_only boolean not null default false,
    destructive boolean not null default false,
    label text not null,
    note text not null default '',
    enabled boolean not null default false,
    confirm boolean not null default true,
    is_new boolean not null default true,
    removed_at timestamptz,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    -- 工具描述，来自 MCP 服务端 _meta（结构见 internal/platform/tooldesc）。
    meta jsonb not null default '{}',
    primary key (connector_id, name)
);
create index connector_tools_key on connector_tools (key);

create table connector_tokens (
    connector_id uuid not null references connectors(id) on delete cascade,
    user_id uuid not null references users(id),
    access_token text not null,
    refresh_token text,
    expires_at timestamptz,
    scope text not null default '',
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    primary key (connector_id, user_id)
);
create index connector_tokens_user on connector_tokens (user_id);

-- 智能体勾选的工具。管理员关掉的、连接器服务端下线的也留着，恢复后照常可用。
create table agent_tools (
    agent_id uuid not null references agents(id) on delete cascade,
    -- 模型看到的工具名：internal/tools 里定义的名称，或 connector_tools.key。
    tool text not null,
    -- 通用工具和飞书工具为 null。
    connector_id uuid references connectors(id) on delete cascade,
    primary key (agent_id, tool)
);

create table audit_logs (
    id uuid primary key default gen_random_uuid(),
    run_id uuid references runs(id),
    user_id uuid references users(id),
    agent_id uuid references agents(id),
    tool text not null,
    -- 调用时的工具名称和参数摘要；工具以后改名或删除，已有的记录不变。
    label text not null,
    summary text not null,
    -- 工具所属的连接器。通用工具、飞书工具和电脑的工具为 null，连接器删除后也为 null。
    connector_id uuid references connectors(id) on delete set null,
    args jsonb,
    output text,
    is_error boolean not null default false,
    duration_ms integer,
    created_at timestamptz not null default now()
);
create index audit_logs_time on audit_logs (created_at);
create index audit_logs_connector on audit_logs (connector_id, created_at);

create table sandbox_settings (
    -- 单行设置。
    id boolean primary key default true check (id),
    enabled boolean not null default false,
    -- 兼容 E2B 的控制面 API、访问沙箱内 envd 的代理地址、路由域名及默认模板。
    api_url text not null default '',
    api_key text,
    proxy_url text not null default '',
    domain text not null default '',
    template text not null default 'orvia-sandbox',
    -- open | allowlist | closed
    network text not null default 'open',
    allow_domains text[] not null default '{}',
    max_running int not null default 2,
    idle_minutes int not null default 10,
    -- 沙箱闲置超过该天数即销毁；最多保留 max_paused 个暂停的沙箱（0 表示不限制）。暂停的沙箱也占服务端磁盘。
    keep_days int not null default 7,
    max_paused int not null default 20,
    -- 附件与成品在最后一次使用后保留的天数，到期后删除。
    file_days int not null default 90,
    updated_at timestamptz not null default now(),
    -- 可选规格：[{template, name, description}]；智能体未指定时用 template。
    specs jsonb not null default '[]'
);
insert into sandbox_settings default values;

-- 每个会话对应的沙箱。已销毁的沙箱保留记录（标记 killed_at），直到被新沙箱替换。
create table sandboxes (
    conversation_id uuid primary key references conversations(id) on delete cascade,
    sandbox_id text not null,
    created_at timestamptz not null default now(),
    last_used_at timestamptz not null default now(),
    killed_at timestamptz,
    -- 创建时使用的模板与网络策略；后续 run 需要不同配置时销毁重建。
    template text not null default '',
    network text not null default ''
);
create index sandboxes_live on sandboxes (last_used_at) where killed_at is null;

-- 不属于会话的沙箱（如文件预览）在运行额度中占用的名额，释放或过期后回收；会话沙箱通过 sandboxes 行占额。
create table sandbox_ephemeral (
    id uuid primary key default gen_random_uuid(),
    expires_at timestamptz not null
);
create index sandbox_ephemeral_expiry on sandbox_ephemeral (expires_at);

-- 文件库：附件（input）与智能体在 outputs/ 中生成的成品（output）；同一路径每次变更生成新版本。
create table files (
    id uuid primary key default gen_random_uuid(),
    conversation_id uuid not null references conversations(id) on delete cascade,
    run_id uuid references runs(id) on delete set null,
    user_id uuid references users(id) on delete set null,
    -- input | output
    source text not null,
    -- 相对于沙箱 /workspace 的路径，例如 outputs/周报.pptx。
    path text not null,
    version int not null,
    name text not null,
    mime_type text not null,
    size bigint not null,
    sha256 text not null,
    delivered boolean not null default false,
    content bytea not null,
    created_at timestamptz not null default now(),
    last_used_at timestamptz not null default now(),
    -- null = 尚未生成预览，false = 无法预览。
    has_preview boolean,
    unique (conversation_id, path, version)
);
create index files_expiry on files (last_used_at);
create index files_delivered_run on files (run_id) where delivered;

-- 预览内容按预览方式生成（internal/files）：Office 文件存 LibreOffice 转出的 PDF，xlsx 存解析出的表格 JSON（结构见 internal/files/preview_sheet.go）。
-- PDF、图片、文本直接显示原文件，不在这里存。行随 files 级联删除，不需要单独清理。
create table file_previews (
    file_id uuid primary key references files(id) on delete cascade,
    -- application/pdf 或 application/json
    content_type text not null,
    body bytea not null
);

create table skills (
    id uuid primary key default gen_random_uuid(),
    -- 取自 SKILL.md。
    name text not null,
    description text not null,
    license text not null default '',
    -- github | upload
    source text not null,
    -- 来源位置（owner/repo、GitHub/skills.sh 链接或上传文件名）、包内子目录路径及拉取时的 commit。
    source_url text not null default '',
    path text not null default '',
    ref text not null default '',
    -- 技能目录的 tar.gz 压缩包。
    archive bytea not null,
    size int not null,
    files int not null,
    enabled boolean not null default true,
    created_by uuid references users(id) on delete set null,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    -- 名片：中文名称、功能简介、分组与图标及员工常见提问示例。安装后由模型生成（推荐技能自带预设），管理员可编辑；生成前为 null。
    profile jsonb,
    unique (name)
);

-- 企业的 OIDC 身份源，只有这一行；没有行表示没有配置。
create table oidc_provider (
    id boolean primary key default true check (id),
    -- 登录按钮上的文字。
    name text not null,
    issuer text not null,
    client_id text not null,
    -- crypto.Box 加密。
    client_secret text,
    scopes text not null default 'openid profile email',
    enabled boolean not null default false,
    updated_at timestamptz not null default now()
);

-- 密码登录与初始化失败记录，用于跨接入层节点限流；key 为 "email:<addr>" 或 "ip:<addr>"。
create table sign_in_failures (
    id bigserial primary key,
    key text not null,
    created_at timestamptz not null default now()
);
create index sign_in_failures_key on sign_in_failures (key, created_at);
