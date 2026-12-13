import { useEffect, useEffectEvent, useRef, useState } from "react";

import { linkClick, navigate } from "@/app/router";
import { PaneHeader } from "@/layout/PaneHeader";
import { fmtNum, fmtTime, pct } from "@/lib/format";
import {
  Badge,
  Button,
  Card,
  Checkbox,
  CopyButton,
  Empty,
  Field,
  Input,
  Loading,
  Switch,
  Tabs,
  Textarea,
  confirmDialog,
  cx,
  toast,
} from "@/ui";
import { ChevronDown, External, Refresh } from "@/ui/icons";

import {
  useConnector,
  useDeleteConnector,
  useSaveConnectorTools,
  useTestConnector,
  useUpdateConnector,
} from "../api";
import { Stat } from "../integrations/parts";
import { ConnectorMark } from "./marks";
import { AuthPicker, ConnectorStatus, CredentialFields, TransportSelect } from "./parts";
import {
  AUTH_LABEL,
  type AuthMode,
  type ConnectorDetail,
  type ConnectorTool,
  type TestResult,
  type ToolChange,
  type Transport,
} from "./types";

type Tab = "tools" | "settings" | "usage";

export function ConnectorPage({ id }: { id: string }) {
  const { data: d, error } = useConnector(id);
  const update = useUpdateConnector(id);
  const test = useTestConnector(id);
  const [tab, setTab] = useState<Tab>("tools");
  const [result, setResult] = useState<TestResult | null>(null);

  function runTest() {
    setResult(null);
    test.mutate(undefined, {
      onSuccess: (r) => {
        setResult(r);
        if (r.ok) toast(`连接成功，共 ${r.tools} 个工具`);
      },
      onError: (e) => toast(e.message, "error"),
    });
  }

  // 刚添加且尚未测试过的 MCP 连接器打开详情时自动触发一次连通性测试。
  const autoTested = useRef(false);
  const startTest = useEffectEvent(runTest);
  const untested = d?.kind === "mcp" && d.status === "unknown";
  useEffect(() => {
    if (untested && !autoTested.current) {
      autoTested.current = true;
      startTest();
    }
  }, [untested]);

  async function setEnabled(enabled: boolean) {
    if (
      !enabled &&
      !(await confirmDialog({
        title: "停用这个连接器？",
        body: "停用后智能体立即不再看到它的工具。员工的授权和工具设置都会保留。",
        confirmLabel: "停用",
        danger: true,
      }))
    )
      return;
    update.mutate(
      { enabled },
      {
        onSuccess: () => toast(enabled ? "已启用" : "已停用"),
        onError: (e) => toast(e.message, "error"),
      },
    );
  }

  return (
    <>
      <PaneHeader
        title={
          <span className="flex items-center gap-1.5">
            <a
              href="/admin/connectors"
              onClick={linkClick("/admin/connectors")}
              className="font-normal text-muted hover:text-fg"
            >
              连接器
            </a>
            <span className="font-normal text-faint">/</span>
            {d && (
              <ConnectorMark
                template={d.template}
                iconUrl={d.iconUrl}
                muted={!d.enabled}
                size="h-6 w-6 rounded-[8px]"
              />
            )}
            {d?.name ?? "…"}
          </span>
        }
        meta={d && <ConnectorStatus c={d} />}
        actions={
          d && (
            <div className="flex items-center gap-3">
              {d.kind === "mcp" && (
                <Button
                  size="sm"
                  icon={<Refresh className="h-3.5 w-3.5" />}
                  loading={test.isPending}
                  onClick={runTest}
                >
                  测试连接
                </Button>
              )}
              <label className="flex items-center gap-2 pr-1 text-[13px] text-muted">
                启用
                <Switch
                  label="启用连接器"
                  checked={d.enabled}
                  onChange={(v) => void setEnabled(v)}
                />
              </label>
            </div>
          )
        }
      />
      <div className="page-scroll min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-5xl px-5 py-7 md:px-8">
          {error ? (
            <Card>
              <Empty>{error.message}</Empty>
            </Card>
          ) : !d ? (
            <Loading />
          ) : (
            <>
              <TestBanner d={d} result={result} testing={test.isPending} />
              <Tabs
                value={tab}
                onChange={setTab}
                tabs={[
                  {
                    value: "tools",
                    label: (
                      <>
                        工具
                        {d.tools.some((t) => t.isNew && !t.removed) && (
                          <span className="h-1.5 w-1.5 rounded-full bg-accent" />
                        )}
                      </>
                    ),
                    content: <ToolsTab d={d} onRefresh={runTest} refreshing={test.isPending} />,
                  },
                  { value: "settings", label: "设置", content: <SettingsTab d={d} /> },
                  { value: "usage", label: "使用", content: <UsageTab d={d} /> },
                ]}
              />
            </>
          )}
        </div>
      </div>
    </>
  );
}

function TestBanner({
  d,
  result,
  testing,
}: {
  d: ConnectorDetail;
  result: TestResult | null;
  testing: boolean;
}) {
  if (testing)
    return (
      <div className="mb-6 rounded-xl border border-line bg-sunken px-4 py-3 text-[13.5px] text-muted">
        正在连接 {d.url.replace(/\?.*$/, "")} …
      </div>
    );
  if (result?.needsAuth)
    return (
      <div className="mb-6 flex flex-wrap items-center gap-3 rounded-xl border border-accent/30 bg-accent-soft/50 px-4 py-3">
        <div className="min-w-0 flex-1 text-[13.5px] leading-relaxed">
          <div className="font-medium">需要先用你自己的账号授权一次</div>
          <div className="text-muted">
            这个连接器按员工本人授权。授权完成后回到这里，再点一次「测试连接」。
          </div>
        </div>
        <a href={result.authUrl} target="_blank" rel="noreferrer">
          <Button
            variant="primary"
            size="sm"
            icon={<External className="h-3.5 w-3.5" />}
            tabIndex={-1}
          >
            去授权
          </Button>
        </a>
      </div>
    );
  if (result && !result.ok)
    return (
      <div className="mb-6 rounded-xl border border-bad/30 bg-bad/5 px-4 py-3 text-[13.5px] leading-relaxed text-bad">
        连接失败：{result.error}
      </div>
    );
  if (result?.ok)
    return (
      <div className="mb-6 rounded-xl border border-ok/30 bg-ok/5 px-4 py-3 text-[13.5px] leading-relaxed">
        连接成功
        {result.server &&
          `（${result.server}，${result.transport === "sse" ? "SSE" : "Streamable HTTP"}）`}
        ，共 {result.tools} 个工具
        {result.added > 0 && `，新增 ${result.added} 个`}
        {result.removed > 0 && `，下线 ${result.removed} 个`}。
        {d.tools.every((t) => !t.enabled) && "在下面启用需要的工具。"}
      </div>
    );
  if (d.enabled && d.status === "error")
    return (
      <div className="mb-6 rounded-xl border border-bad/30 bg-bad/5 px-4 py-3 text-[13.5px] leading-relaxed text-bad">
        {d.statusDetail ?? "连接失败"}
        {d.checkedAt && <span className="ml-2 text-faint">（{fmtTime(d.checkedAt)}）</span>}
      </div>
    );
  return null;
}

type Draft = Record<string, ToolChange>;

const draftOf = (tools: ConnectorTool[]): Draft =>
  Object.fromEntries(
    tools.map((t) => [
      t.name,
      { name: t.name, enabled: t.enabled, label: t.label, note: t.note, confirm: t.confirm },
    ]),
  );

function ToolsTab({
  d,
  onRefresh,
  refreshing,
}: {
  d: ConnectorDetail;
  onRefresh: () => void;
  refreshing: boolean;
}) {
  const save = useSaveConnectorTools(d.id);
  const [draft, setDraft] = useState<Draft>(() => draftOf(d.tools));
  const [open, setOpen] = useState<string | null>(null);
  // 刷新拉取到新工具时合入草稿，同时保留当前未保存的编辑。
  const [base, setBase] = useState(d.tools);
  if (base !== d.tools) {
    setBase(d.tools);
    setDraft((cur) => ({
      ...draftOf(d.tools),
      ...Object.fromEntries(Object.entries(cur).filter(([k]) => d.tools.some((t) => t.name === k))),
    }));
  }

  const active = d.tools.filter((t) => !t.removed);
  const removed = d.tools.filter((t) => t.removed);
  const changed = d.tools.filter((t) => {
    const x = draft[t.name];
    return (
      x &&
      (x.enabled !== t.enabled ||
        x.label !== t.label ||
        x.note !== t.note ||
        x.confirm !== t.confirm)
    );
  });
  const seenNew = d.tools.some((t) => t.isNew);
  const set = (name: string, patch: Partial<ToolChange>) =>
    setDraft((x) => ({ ...x, [name]: { ...x[name], ...patch } }));

  function submit() {
    save.mutate(
      d.tools.map((t) => draft[t.name]),
      { onSuccess: () => toast("已保存"), onError: (e) => toast(e.message, "error") },
    );
  }

  // 内置工具包随 Orvia 版本提供，不支持手动刷新，且需确认的工具强制不可取消确认。
  const pack = d.kind !== "mcp";

  if (d.tools.length === 0)
    return (
      <Card className="px-6 py-10 text-center">
        <p className="text-[13.5px] text-muted">
          还没有拉取到工具。连接成功后，这里会列出服务提供的所有工具。
        </p>
        <Button
          className="mt-4"
          size="sm"
          icon={<Refresh className="h-3.5 w-3.5" />}
          loading={refreshing}
          onClick={onRefresh}
        >
          刷新工具
        </Button>
      </Card>
    );

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <p className="mr-auto text-[13px] text-muted">
          共 {active.length} 个工具，已启用 {active.filter((t) => draft[t.name]?.enabled).length}{" "}
          个。
          {pack
            ? "这些工具由 Orvia 提供，随版本更新；员工授权要哪些飞书权限，跟着这里开着的工具走。"
            : "新拉到的工具默认不启用；有副作用的默认要发起人确认。"}
        </p>
        {!pack && (
          <>
            <Button
              size="sm"
              onClick={() =>
                active.filter((t) => t.readOnly).forEach((t) => set(t.name, { enabled: true }))
              }
            >
              启用全部只读工具
            </Button>
            <Button
              size="sm"
              icon={<Refresh className="h-3.5 w-3.5" />}
              loading={refreshing}
              onClick={onRefresh}
            >
              刷新工具
            </Button>
          </>
        )}
      </div>

      <Card className="divide-y divide-line overflow-hidden">
        {active.map((t) => (
          <ToolRow
            key={t.name}
            t={t}
            x={draft[t.name]}
            pack={pack}
            open={open === t.name}
            onToggle={() => setOpen(open === t.name ? null : t.name)}
            onChange={(p) => set(t.name, p)}
          />
        ))}
      </Card>

      {removed.length > 0 && (
        <div>
          <h3 className="mb-2 text-[13px] font-medium text-muted">已下线</h3>
          <Card className="divide-y divide-line overflow-hidden">
            {removed.map((t) => (
              <div
                key={t.name}
                className="flex items-center gap-3 px-4 py-3 text-[13.5px] text-faint"
              >
                <span className="font-medium">{t.label}</span>
                <span className="font-mono text-xs">{t.name}</span>
                <span className="ml-auto text-xs">服务不再提供，智能体会自动跳过</span>
              </div>
            ))}
          </Card>
        </div>
      )}

      {(changed.length > 0 || seenNew) && (
        <div className="sticky bottom-4 flex items-center gap-3 rounded-xl border border-line bg-panel px-4 py-3 shadow-float">
          <span className="text-[13.5px] text-muted">
            {changed.length > 0
              ? `改了 ${changed.length} 个工具`
              : "有新工具，看过后保存即可清除提示"}
          </span>
          {save.error && <span className="text-sm text-bad">{save.error.message}</span>}
          <Button
            className="ml-auto"
            size="sm"
            onClick={() => setDraft(draftOf(d.tools))}
            disabled={changed.length === 0}
          >
            还原
          </Button>
          <Button size="sm" variant="primary" loading={save.isPending} onClick={submit}>
            保存
          </Button>
        </div>
      )}
    </div>
  );
}

function ToolRow({
  t,
  x,
  pack,
  open,
  onToggle,
  onChange,
}: {
  t: ConnectorTool;
  x: ToolChange;
  pack: boolean;
  open: boolean;
  onToggle: () => void;
  onChange: (p: Partial<ToolChange>) => void;
}) {
  if (!x) return null;
  const params = Object.entries(t.inputSchema?.properties ?? {});
  const required = new Set(t.inputSchema?.required ?? []);
  return (
    <div className={cx("px-4 py-3", !x.enabled && "bg-sunken/30")}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <Switch
          label={`启用 ${t.label}`}
          checked={x.enabled}
          onChange={(v) => onChange({ enabled: v })}
        />
        <Input
          value={x.label}
          onChange={(e) => onChange({ label: e.target.value })}
          maxLength={40}
          className="h-8 !w-44 py-1 text-[13.5px] font-medium"
          aria-label="中文名"
        />
        <span className="font-mono text-xs text-faint">{t.name}</span>
        {t.isNew && <Badge tone="accent">新</Badge>}
        {t.destructive ? (
          <Badge tone="bad">破坏性</Badge>
        ) : t.readOnly ? (
          <Badge tone="ok">只读</Badge>
        ) : (
          <Badge tone="warn">有副作用</Badge>
        )}
        {pack ? (
          <span className="ml-auto text-[13px] text-muted">
            {t.confirm ? "始终先让发起人确认" : ""}
          </span>
        ) : (
          <label className="ml-auto flex items-center gap-1.5 text-[13px] text-muted">
            <Checkbox checked={x.confirm} onChange={(v) => onChange({ confirm: v })} />
            执行前确认
          </label>
        )}
        <button
          type="button"
          onClick={onToggle}
          className="grid h-7 w-7 place-items-center rounded-lg text-faint hover:bg-hover hover:text-fg"
          aria-label="展开"
        >
          <ChevronDown className={cx("h-4 w-4 transition", open && "rotate-180")} />
        </button>
      </div>
      {!open && t.description && (
        <p className="mt-1.5 line-clamp-1 pl-[52px] text-xs text-muted">{t.description}</p>
      )}
      {open && (
        <div className="mt-3 space-y-3 pl-[52px]">
          {t.description && (
            <p className="text-[13px] leading-relaxed whitespace-pre-wrap text-muted">
              {t.description}
            </p>
          )}
          {params.length > 0 && (
            <div className="rounded-lg bg-sunken px-3 py-2">
              <div className="mb-1 text-xs font-medium text-faint">参数</div>
              <ul className="space-y-0.5 text-xs">
                {params.map(([k, p]) => (
                  <li key={k}>
                    <span className="font-mono">{k}</span>
                    {required.has(k) && <span className="text-bad">*</span>}
                    {p.type && <span className="ml-1.5 text-faint">{p.type}</span>}
                    {p.description && <span className="ml-1.5 text-muted">{p.description}</span>}
                  </li>
                ))}
              </ul>
            </div>
          )}
          <Field label="补充说明" hint="接在工具说明后面给模型看，写公司自己的用法">
            <Textarea
              value={x.note}
              onChange={(e) => onChange({ note: e.target.value })}
              rows={2}
              maxLength={1000}
              placeholder="比如：查询订单时优先用订单号"
            />
          </Field>
        </div>
      )}
    </div>
  );
}

interface Settings {
  name: string;
  description: string;
  url: string;
  transport: Transport;
  auth: AuthMode;
  header: string;
  value: string;
  clientId: string;
  clientSecret: string;
  instructions: string;
  timeoutSeconds: number;
  iconUrl: string;
}

const settingsOf = (d: ConnectorDetail): Settings => ({
  name: d.name,
  description: d.description,
  url: d.url,
  transport: d.transport,
  auth: d.auth,
  header: d.credential.header ?? "Authorization",
  value: "",
  clientId: d.oauth?.manual ? (d.oauth.clientId ?? "") : "",
  clientSecret: "",
  instructions: d.instructions,
  timeoutSeconds: d.timeoutSeconds,
  iconUrl: d.iconUrl ?? "",
});

function SettingsTab({ d }: { d: ConnectorDetail }) {
  const update = useUpdateConnector(d.id);
  const remove = useDeleteConnector();
  const [s, setS] = useState<Settings>(() => settingsOf(d));
  const [base, setBase] = useState(d);
  if (base !== d) {
    setBase(d);
    setS(settingsOf(d));
  }
  const set = (p: Partial<Settings>) => setS((x) => ({ ...x, ...p }));

  const pack = d.kind !== "mcp";

  function submit() {
    if (pack) {
      update.mutate(
        { instructions: s.instructions, iconUrl: s.iconUrl },
        { onSuccess: () => toast("已保存"), onError: (e) => toast(e.message, "error") },
      );
      return;
    }
    update.mutate(
      {
        name: s.name,
        description: s.description,
        url: s.url,
        transport: s.transport,
        auth: s.auth,
        instructions: s.instructions,
        timeoutSeconds: s.timeoutSeconds,
        iconUrl: s.iconUrl,
        ...(s.auth === "shared" ? { header: s.header, value: s.value } : {}),
        ...(s.auth === "user_oauth" ? { clientId: s.clientId, clientSecret: s.clientSecret } : {}),
      },
      { onSuccess: () => toast("已保存"), onError: (e) => toast(e.message, "error") },
    );
  }

  async function regenerate() {
    if (
      !(await confirmDialog({
        title: "重新生成签名密钥？",
        body: "旧密钥立即失效。你们的 MCP 服务换上新密钥之前，调用会校验失败。",
        confirmLabel: "重新生成",
        danger: true,
      }))
    )
      return;
    update.mutate(
      { regenerateKey: true },
      { onSuccess: () => toast("已生成新密钥"), onError: (e) => toast(e.message, "error") },
    );
  }

  async function del() {
    const ok = await confirmDialog({
      title: `删除「${d.name}」？`,
      body: "它的工具会从所有智能体里移除，员工的授权也会一并删除。审计日志保留。这个操作不能撤销。",
      confirmLabel: "删除",
      danger: true,
    });
    if (!ok) return;
    remove.mutate(d.id, {
      onSuccess: () => {
        toast("已删除");
        navigate("/admin/connectors");
      },
      onError: (e) => toast(e.message, "error"),
    });
  }

  return (
    <div className="space-y-6">
      <Card className="space-y-5 p-5">
        <div className="flex items-start gap-3">
          <span className="mt-[26px]">
            <ConnectorMark
              template={d.template}
              iconUrl={s.iconUrl.trim() || null}
              size="h-[38px] w-[38px] rounded-[12px]"
            />
          </span>
          <div className="min-w-0 flex-1">
            <Field label="图标链接" hint="一张图片的网址，正方形效果最好。留空用默认图标">
              <Input
                value={s.iconUrl}
                onChange={(e) => set({ iconUrl: e.target.value })}
                placeholder="https://example.com/logo.png"
                className="font-mono text-[13px]"
              />
            </Field>
          </div>
        </div>
        {!pack && (
          <>
            <div className="grid gap-4 sm:grid-cols-[1fr_180px]">
              <Field label="名称">
                <Input
                  value={s.name}
                  onChange={(e) => set({ name: e.target.value })}
                  maxLength={40}
                />
              </Field>
              <Field label="标识" hint="工具名前缀，不能修改">
                <Input value={d.slug} disabled className="font-mono text-[13px]" />
              </Field>
            </div>
            <Field label="服务地址">
              <Input
                value={s.url}
                onChange={(e) => set({ url: e.target.value })}
                className="font-mono text-[13px]"
              />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="协议">
                <TransportSelect value={s.transport} onChange={(transport) => set({ transport })} />
              </Field>
              <Field label="超时（秒）" hint="单次调用最长等待时间">
                <Input
                  type="number"
                  min={5}
                  max={300}
                  value={s.timeoutSeconds}
                  onChange={(e) => set({ timeoutSeconds: Number(e.target.value) })}
                />
              </Field>
            </div>
            <Field label="备注">
              <Input
                value={s.description}
                onChange={(e) => set({ description: e.target.value })}
                maxLength={200}
              />
            </Field>
          </>
        )}
      </Card>

      {pack ? (
        <Card className="space-y-1 p-5">
          <h3 className="text-[14px] font-medium">身份方式</h3>
          <p className="text-[13px] leading-relaxed text-muted">
            用员工自己关联的飞书账号，只能看到他本来有权限的内容。员工在个人页面关联飞书；缺权限时会请他补授权一次。
          </p>
        </Card>
      ) : (
        <Card className="space-y-4 p-5">
          <div>
            <h3 className="text-[14px] font-medium">身份方式</h3>
            <p className="mt-0.5 text-xs text-faint">换一种方式后，原来的凭据和员工授权都会清除</p>
          </div>
          <AuthPicker value={s.auth} onChange={(auth) => set({ auth })} />
          {s.auth === d.auth && (
            <CredentialFields
              auth={s.auth}
              header={s.header}
              value={s.value}
              valueHint={d.credential.valueHint}
              clientId={s.clientId}
              clientSecret={s.clientSecret}
              hasClientSecret={d.credential.hasClientSecret}
              redirectUri={d.redirectUri}
              onChange={(p) => set(p)}
            />
          )}
          {s.auth !== d.auth && s.auth === "shared" && (
            <CredentialFields
              auth="shared"
              header={s.header}
              value={s.value}
              clientId=""
              clientSecret=""
              onChange={(p) => set(p)}
            />
          )}
          {s.auth === "identity" && d.auth === "identity" && d.credential.identityKey && (
            <IdentityKey d={d} onRegenerate={() => void regenerate()} />
          )}
          {s.auth === "identity" && d.auth !== "identity" && (
            <p className="text-xs text-muted">保存后生成签名密钥。</p>
          )}
        </Card>
      )}

      <Card className="space-y-3 p-5">
        <div>
          <h3 className="text-[14px] font-medium">连接器说明</h3>
          <p className="mt-0.5 text-xs text-faint">
            智能体用到这个连接器时，这段话会附在系统提示词后面。服务自带的使用说明会预填在这里。
          </p>
        </div>
        <Textarea
          value={s.instructions}
          onChange={(e) => set({ instructions: e.target.value })}
          rows={5}
          maxLength={4000}
          placeholder="比如：客户编号以 C 开头；查询金额时注明币种"
        />
      </Card>

      <div className="flex items-center gap-3">
        <Button variant="primary" loading={update.isPending} onClick={submit}>
          保存设置
        </Button>
        {pack ? (
          <span className="ml-auto text-xs text-faint">
            跟着「接入」走，不能单独删除；不想用可以在右上角停用
          </span>
        ) : (
          <Button
            variant="ghost"
            className="ml-auto text-bad"
            loading={remove.isPending}
            onClick={() => void del()}
          >
            删除连接器
          </Button>
        )}
      </div>
    </div>
  );
}

function IdentityKey({ d, onRegenerate }: { d: ConnectorDetail; onRegenerate: () => void }) {
  const [shown, setShown] = useState(false);
  const key = d.credential.identityKey!;
  return (
    <div className="space-y-3 rounded-xl bg-sunken p-4">
      <div>
        <div className="mb-1.5 text-[13px] font-medium">签名密钥</div>
        <div className="flex items-center gap-2 rounded-lg bg-panel py-1.5 pr-1.5 pl-3">
          <span className="min-w-0 flex-1 truncate font-mono text-[12.5px]">
            {shown ? key : "•".repeat(32)}
          </span>
          <Button size="sm" variant="ghost" onClick={() => setShown(!shown)}>
            {shown ? "隐藏" : "显示"}
          </Button>
          <CopyButton value={key} />
          <Button size="sm" variant="ghost" onClick={onRegenerate}>
            重新生成
          </Button>
        </div>
      </div>
      <div className="text-xs leading-relaxed text-muted">
        <p>
          每次调用都带请求头 <code className="font-mono text-fg">{d.identityHeader}</code>，值是一个
          JWT（HS256，用这把密钥签名，5 分钟有效）。服务端校验签名、
          <code className="font-mono">exp</code> 和 <code className="font-mono">aud</code>
          （等于服务地址，不含查询参数）后，按下面的字段确定员工：
        </p>
        <ul className="mt-1.5 list-disc space-y-0.5 pl-5">
          <li>
            <code className="font-mono">sub</code>：Orvia 里的员工 ID；
            <code className="font-mono">name</code>：姓名
          </li>
          <li>
            <code className="font-mono">feishu_open_id</code>、
            <code className="font-mono">feishu_union_id</code>、
            <code className="font-mono">feishu_app_id</code>：员工的飞书身份
          </li>
          <li>
            <code className="font-mono">tenant</code>：企业 ID；
            <code className="font-mono">jti</code>：每次不同，可用来防重放
          </li>
        </ul>
      </div>
    </div>
  );
}

function UsageTab({ d }: { d: ConnectorDetail }) {
  const u = d.usage;
  const audit = `/admin/audit?connector=${d.slug}`;
  return (
    <div className="space-y-5">
      <Card className="grid grid-cols-2 gap-4 px-5 py-4 sm:grid-cols-4">
        <Stat label="近 7 天调用" value={fmtNum(u.calls)} />
        <Stat label="失败率" value={u.calls ? pct(u.errors, u.calls) : "—"} />
        <Stat label="近 7 天使用人数" value={fmtNum(u.people)} />
        <Stat
          label={d.auth === "user_oauth" ? "已授权员工" : "身份方式"}
          value={d.auth === "user_oauth" ? fmtNum(u.grants) : AUTH_LABEL[d.auth]}
        />
      </Card>
      <Card className="p-5">
        <h3 className="mb-3 text-[14px] font-medium">在用的智能体</h3>
        {u.agents.length === 0 ? (
          <p className="text-[13.5px] text-muted">
            还没有智能体启用它的工具。到「智能体」里编辑，在工具里勾选「{d.name}」下的工具。
          </p>
        ) : (
          <ul className="divide-y divide-line">
            {u.agents.map((a) => (
              <li key={a.id} className="flex items-center justify-between py-2.5 text-[13.5px]">
                <span className="font-medium">{a.name}</span>
                <span className="text-muted">启用了 {a.tools} 个工具</span>
              </li>
            ))}
          </ul>
        )}
      </Card>
      <a
        href={audit}
        onClick={linkClick(audit)}
        className="inline-flex items-center gap-1 text-[13.5px] text-accent hover:underline"
      >
        查看它的审计日志
      </a>
    </div>
  );
}
