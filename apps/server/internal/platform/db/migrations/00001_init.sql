-- +goose Up

create table tenants (
    id uuid primary key default gen_random_uuid(),
    slug text not null unique,
    name text not null,
    created_at timestamptz not null default now(),
    member_password_login boolean not null default true,
    -- 仅当租户恰好配置了唯一一种单点登录或 IM 登录方式时生效。
    sso_auto_redirect boolean not null default false
);

create table users (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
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
create unique index users_email on users (tenant_id, lower(email)) where email is not null;

-- 模型服务的密钥只发给该服务的 base_url；智能体只引用模型。
create table model_services (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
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
    unique (tenant_id, name)
);

create table models (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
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
create unique index models_one_default on models (tenant_id) where is_default;

create table agents (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    name text not null,
    description text not null default '',
    system_prompt text not null,
    tools jsonb not null default '[]',
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    -- 允许使用的技能名列表；null 表示可使用所有已启用技能。
    skills jsonb,
    -- 电脑配置：{spec, network, allowDomains}；字段为空或 null 时沿用租户默认配置。
    computer jsonb,
    max_turns integer not null default 60,
    -- 形象：引用角色库（internal/persona/characters）中的像素角色及配色，如 {"character": "cat", "variant": "orange"}。
    persona jsonb not null,
    -- null 表示使用默认模型。
    model_id uuid references models(id) on delete restrict
);

create table channels (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    type text not null,
    name text not null,
    app_id text not null,
    agent_id uuid not null references agents(id),
    enabled boolean not null default true,
    created_at timestamptz not null default now(),
    secret text,
    settings jsonb not null default '{}',
    updated_at timestamptz not null default now()
);
create unique index channels_app on channels (type, app_id);

create table conversations (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    agent_id uuid not null references agents(id),
    channel_id uuid references channels(id),
    -- web | feishu_p2p | feishu_group | scheduled
    kind text not null,
    external_id text,
    title text,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    user_id uuid references users(id),
    deleted_at timestamptz,
    -- 图片水位线：seq 小于它的消息，图片在发给模型前替换为占位文本；messages.data 中的原图不改。只前移（见 internal/agent 的 trimImages）。
    image_pruned_before_seq integer not null default 0
);
create unique index conversations_external on conversations (channel_id, external_id);
create index conversations_user on conversations (user_id, updated_at);

create table runs (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    conversation_id uuid not null references conversations(id),
    agent_id uuid not null references agents(id),
    user_id uuid references users(id),
    -- queued | running | succeeded | failed | aborted | merged
    status text not null default 'queued',
    prompt text not null,
    source jsonb,
    -- 飞书事件重投会带相同的 message_id，靠唯一约束去重。
    external_message_id text unique,
    error text,
    usage jsonb,
    created_at timestamptz not null default now(),
    started_at timestamptz,
    finished_at timestamptz,
    -- 合并消息：回复进行中同一成员发来的新消息并入该 run，status 记为 merged。
    merged_into uuid references runs(id) on delete set null,
    -- 并入时 lead run 已写到的消息 seq，时间线按它排列合并消息。
    merged_after_seq integer,
    user_error text
);
create index runs_conversation on runs (conversation_id, created_at);
create unique index runs_one_running_per_conversation on runs (tenant_id, conversation_id) where status = 'running';
create index runs_merged_into on runs (merged_into) where merged_into is not null;
create index runs_timeline on runs (tenant_id, conversation_id, created_at, id) where merged_into is null;

-- 只追加，不改写：清理旧图片靠 conversations.image_pruned_before_seq。
create table messages (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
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

create table audit_logs (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    run_id uuid references runs(id),
    user_id uuid references users(id),
    agent_id uuid references agents(id),
    tool text not null,
    args jsonb,
    output text,
    is_error boolean not null default false,
    duration_ms integer,
    created_at timestamptz not null default now()
);
create index audit_logs_tenant_time on audit_logs (tenant_id, created_at);

create table external_identities (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    user_id uuid not null references users(id),
    -- feishu | oidc。oidc 时 app_id 为 identity_providers.id，external_id 为 sub。
    provider text not null,
    app_id text not null,
    external_id text not null,
    union_id text,
    created_at timestamptz not null default now()
);
create unique index external_identities_key on external_identities (provider, app_id, external_id);

create table pending_actions (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    run_id uuid references runs(id),
    user_id uuid not null references users(id),
    kind text not null,
    payload jsonb not null,
    status text not null default 'pending',
    card_message_id text,
    created_at timestamptz not null default now(),
    decided_at timestamptz,
    tool_call_id text,
    detail text
);
create index pending_actions_run_created on pending_actions (run_id, created_at);

create table user_tokens (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    user_id uuid not null references users(id),
    provider text not null,
    app_id text not null,
    access_token text not null,
    refresh_token text,
    expires_at timestamptz not null,
    refresh_expires_at timestamptz,
    scope text not null default '',
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);
create unique index user_tokens_key on user_tokens (user_id, provider, app_id);

create table web_sessions (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    user_id uuid not null references users(id),
    token_hash text not null unique,
    expires_at timestamptz not null,
    created_at timestamptz not null default now()
);

create unlogged table live_events (
    id bigserial primary key,
    tenant_id uuid not null references tenants(id),
    conversation_id uuid not null references conversations(id),
    run_id uuid,
    type text not null,
    data jsonb not null,
    created_at timestamptz not null default now()
);
comment on table live_events is '在线推送缓冲不写 WAL。重启后缓冲丢失时，从业务表恢复时间线。worker 每小时清理 1 小时前的记录。';
create index live_events_conversation on live_events (conversation_id, id);
create index live_events_created_at on live_events (created_at);

create table scheduled_tasks (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    user_id uuid not null references users(id),
    agent_id uuid not null references agents(id),
    name text not null,
    prompt text not null,
    cron text not null,
    timezone text not null default 'Asia/Shanghai',
    target jsonb not null,
    enabled boolean not null default true,
    conversation_id uuid references conversations(id),
    last_run_at timestamptz,
    last_status text,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    deleted_at timestamptz,
    -- 调度器轮询该列找到期任务。
    next_run_at timestamptz
);
create index scheduled_tasks_user on scheduled_tasks (user_id);
create index scheduled_tasks_due on scheduled_tasks (next_run_at) where enabled and deleted_at is null;

-- 飞书长连接的健康状态，任意进程都能读取。
create table integration_status (
    platform text not null,
    app_id text not null,
    -- idle | connecting | connected | reconnecting | failed
    state text not null,
    error text,
    -- 接入层持有连接期间每 30 秒刷新一次；超过 90 秒未更新即视为无连接。
    updated_at timestamptz not null default now(),
    last_event_at timestamptz,
    primary key (platform, app_id)
);

create table connectors (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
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
    icon_url text,
    -- mcp，或原生工具包名称（如 feishu）。原生工具包的工具在 connector_tools 中 key 直接为裸工具名。
    kind text not null default 'mcp'
);
create unique index connectors_slug on connectors (tenant_id, slug);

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
    -- 工具描述，来自工具包代码（internal/platform/tooldesc）或 MCP 服务端 _meta。
    meta jsonb not null default '{}',
    primary key (connector_id, name)
);
create index connector_tools_key on connector_tools (key);

create table connector_tokens (
    connector_id uuid not null references connectors(id) on delete cascade,
    user_id uuid not null references users(id),
    tenant_id uuid not null references tenants(id),
    access_token text not null,
    refresh_token text,
    expires_at timestamptz,
    scope text not null default '',
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    primary key (connector_id, user_id)
);
create index connector_tokens_user on connector_tokens (user_id);

create table sandbox_settings (
    tenant_id uuid primary key references tenants(id) on delete cascade,
    enabled boolean not null default false,
    -- 兼容 E2B 的控制面 API、访问沙箱内 envd 的代理地址、路由域名及默认模板。
    api_url text not null default '',
    api_key text,
    proxy_url text not null default '',
    domain text not null default '',
    template text not null default '',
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

-- 每个会话对应的沙箱。已销毁的沙箱保留记录（标记 killed_at），直到被新沙箱替换。
create table sandboxes (
    conversation_id uuid primary key references conversations(id) on delete cascade,
    tenant_id uuid not null references tenants(id) on delete cascade,
    sandbox_id text not null,
    created_at timestamptz not null default now(),
    last_used_at timestamptz not null default now(),
    killed_at timestamptz,
    -- 创建时使用的模板与网络策略；后续 run 需要不同配置时销毁重建。
    template text not null default '',
    network text not null default ''
);
create index sandboxes_live on sandboxes (tenant_id, last_used_at) where killed_at is null;

-- 不属于会话的沙箱（如文件预览）在租户运行额度中占用的名额，释放或过期后回收；会话沙箱通过 sandboxes 行占额。
create table sandbox_ephemeral (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id) on delete cascade,
    expires_at timestamptz not null
);
create index sandbox_ephemeral_tenant on sandbox_ephemeral (tenant_id, expires_at);

-- 文件库：附件（input）与智能体在 outputs/ 中生成的成品（output）；同一路径每次变更生成新版本。
create table files (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id) on delete cascade,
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
create index files_expiry on files (tenant_id, last_used_at);
create index files_delivered_run on files (run_id) where delivered;

-- 预览内容按预览方式生成（internal/files）：Office 文件存 LibreOffice 转出的 PDF，xlsx 存解析出的表格 JSON（结构见 internal/files/preview_sheet.go）。
-- PDF、图片、文本直接显示原文件，不在这里存。行随 files 级联删除，不需要单独清理。
create table file_previews (
    file_id uuid primary key references files(id) on delete cascade,
    tenant_id uuid not null references tenants(id) on delete cascade,
    -- application/pdf 或 application/json
    content_type text not null,
    body bytea not null
);

create table skills (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id) on delete cascade,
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
    unique (tenant_id, name)
);

-- 管理台目前只编辑一个 OIDC 身份源，表结构与路由按多个设计。
create table identity_providers (
    id uuid primary key default gen_random_uuid(),
    tenant_id uuid not null references tenants(id),
    type text not null default 'oidc',
    name text not null,
    issuer text not null,
    client_id text not null,
    -- crypto.Box 加密。
    client_secret text,
    scopes text not null default 'openid profile email',
    enabled boolean not null default false,
    -- 首次登录且无匹配成员时是否自动创建；关闭时只允许已有成员登录。
    auto_create boolean not null default true,
    -- 允许的邮箱域名（小写，空数组表示不限制），仅在自动创建成员时校验。
    allowed_domains text[] not null default '{}',
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);

-- 密码登录与初始化失败记录，用于跨接入层节点限流；key 为 "email:<addr>" 或 "ip:<addr>"。
create table sign_in_failures (
    id bigserial primary key,
    key text not null,
    created_at timestamptz not null default now()
);
create index sign_in_failures_key on sign_in_failures (key, created_at);
