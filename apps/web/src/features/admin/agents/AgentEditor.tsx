import { useEffect, useRef, useState, type ReactNode } from "react";
import { confirmLeave, useLeaveGuard } from "@/app/leave";
import { linkClick, navigate, setLeaveGuard } from "@/app/router";
import { PaneHeader } from "@/layout/PaneHeader";
import { Badge, Button, Card, Checkbox, Empty, Failed, Field, Input, Loading, Segmented, Select, Switch, Textarea, cx, toast } from "@/ui";
import { ChevronDown, Monitor } from "@/ui/icons";
import { useAgents, useSandbox, useSaveAgent, useSkills, useTools } from "../api";
import { ConnectorMark } from "../connectors/marks";
import { SkillIcon, look } from "../skills/look";
import type { Persona } from "@/features/persona";
import type { Agent, AgentComputer, ModelConfig } from "../types";
import { PersonaPicker } from "./PersonaPicker";
import { COMPUTER, groupsOf, type ToolGroup } from "./tools";

/** A new agent's persona stays null until the admin picks one; the server then gives it the next free look. */
type Draft = Pick<Agent, "name" | "description" | "systemPrompt" | "tools" | "model" | "skills" | "computer" | "maxTurns"> & { persona: Persona | null };

const NEW_AGENT: Draft = { name: "", description: "", systemPrompt: "", tools: ["current_time", "search_docs", "read_doc"], model: null, skills: null, computer: null, maxTurns: 60, persona: null };

const draftOf = (a: Agent): Draft => ({
  name: a.name,
  description: a.description,
  systemPrompt: a.systemPrompt,
  tools: a.tools,
  model: a.model,
  skills: a.skills,
  computer: a.computer,
  maxTurns: a.maxTurns,
  persona: a.persona,
});

const SECTIONS = [
  { id: "basics", label: "基本信息" },
  { id: "look", label: "形象" },
  { id: "prompt", label: "提示词" },
  { id: "model", label: "模型" },
  { id: "abilities", label: "能力" },
  { id: "limits", label: "限制" },
];

/** /admin/agents/new and /admin/agents/:id: one agent's settings on a page of their own. */
export function AgentEditor({ id }: { id: string | null }) {
  const { data: agents, error, refetch, isFetching } = useAgents();
  const { data: catalog, error: catalogError, refetch: refetchCatalog } = useTools();
  const agent = id ? agents?.find((a) => a.id === id) : undefined;
  const [saved, setSaved] = useState<Draft | null>(null);
  const [d, setD] = useState<Draft | null>(null);
  const save = useSaveAgent();

  // Start from the stored agent (or a new one, with the first agent's prompt to edit from) once it is there, and
  // only once per page: a refetch must not wipe the edits.
  const started = useRef<string | null>(null);
  useEffect(() => {
    const key = id ?? "new";
    if (started.current === key || !agents || (id && !agent)) return;
    started.current = key;
    const start = agent ? draftOf(agent) : { ...NEW_AGENT, systemPrompt: agents[0]?.systemPrompt ?? "" };
    setSaved(start);
    setD(start);
  }, [agents, agent, id]);

  const groups = groupsOf(catalog);
  const offered = new Set(groups.flatMap((g) => g.tools.map((t) => t.name)));
  const dirty = !!d && !!saved && JSON.stringify(d) !== JSON.stringify(saved);
  useLeaveGuard(dirty);

  function submit() {
    if (!d) return;
    if (!d.name.trim()) return toast("请填写名称", "error");
    if (d.model && !d.model.model.trim()) return toast("「模型 → 单独指定」里还没填模型名", "error");
    if (!Number.isInteger(d.maxTurns) || d.maxTurns < 5 || d.maxTurns > 200) return toast("每次回复最多步数要在 5 到 200 之间", "error");
    // Tools no longer offered (a connector tool the admin turned off) are dropped on save.
    const tools = d.tools.filter((t) => offered.has(t));
    const model = d.model ? { ...d.model, model: d.model.model.trim(), provider: d.model.provider.trim() } : null;
    save.mutate(
      { id: id ?? undefined, ...d, tools, model },
      {
        onSuccess: (a) => {
          toast("已保存");
          setSaved(draftOf(a));
          setD(draftOf(a));
          if (!id) {
            setLeaveGuard(null);
            navigate(`/admin/agents/${a.id}`, { replace: true });
          }
        },
        onError: (e) => toast(e.message, "error"),
      },
    );
  }

  const title = id ? (agent?.name ?? "智能体") : "新建智能体";
  const missing = !!agents && !!id && !agent && !isFetching;
  const discard = async () => {
    if (await confirmLeave()) setD(saved);
  };

  return (
    <>
      <PaneHeader
        title={
          <span className="flex min-w-0 items-center gap-1.5">
            <a href="/admin/agents" onClick={linkClick("/admin/agents")} className="font-normal text-muted hover:text-fg">
              智能体
            </a>
            <span className="font-normal text-faint">/</span>
            <span className="truncate">{title}</span>
          </span>
        }
        actions={
          d && (
            <div className="flex items-center gap-2">
              {dirty && (
                <span className="mr-1 flex items-center gap-1.5 text-[13px] text-muted" title="有未保存的修改">
                  <span className="h-1.5 w-1.5 rounded-full bg-warn" />
                  <span className="hidden sm:inline">有未保存的修改</span>
                </span>
              )}
              {id ? (
                dirty && (
                  <Button size="sm" variant="ghost" onClick={() => void discard()}>
                    放弃修改
                  </Button>
                )
              ) : (
                <Button size="sm" onClick={() => navigate("/admin/agents")}>
                  取消
                </Button>
              )}
              <Button variant="primary" size="sm" loading={save.isPending} disabled={!!id && !dirty} onClick={submit}>
                {id ? "保存" : "创建"}
              </Button>
            </div>
          )
        }
      />
      {(error && !agents) || (catalogError && !catalog) ? (
        <Failed
          error={error ?? catalogError}
          onRetry={() => {
            void refetch();
            void refetchCatalog();
          }}
        />
      ) : missing ? (
        <Card className="m-8">
          <Empty>找不到这个智能体，可能已经删除</Empty>
        </Card>
      ) : !d || !catalog ? (
        <Loading />
      ) : (
        <Body d={d} setD={setD} groups={groups} defaultModel={catalog.defaultModel} taken={(agents ?? []).filter((a) => a.id !== id).map((a) => a.persona)} />
      )}
    </>
  );
}

function Body({ d, setD, groups, defaultModel, taken }: { d: Draft; setD: (d: Draft) => void; groups: ToolGroup[]; defaultModel?: ModelConfig; taken: Persona[] }) {
  const scroller = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState(SECTIONS[0].id);
  const offered = new Set(groups.flatMap((g) => g.tools.map((t) => t.name)));
  const enabled = d.tools.filter((t) => offered.has(t)).length;

  // The section at the top of the view is the one marked in the nav.
  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const onScroll = () => {
      const top = el.getBoundingClientRect().top + 96;
      let cur = SECTIONS[0].id;
      for (const s of SECTIONS) {
        const sec = document.getElementById(`sec-${s.id}`);
        if (sec && sec.getBoundingClientRect().top <= top) cur = s.id;
      }
      if (el.scrollTop + el.clientHeight >= el.scrollHeight - 4) cur = SECTIONS[SECTIONS.length - 1].id;
      setActive(cur);
    };
    el.addEventListener("scroll", onScroll, { passive: true });
    return () => el.removeEventListener("scroll", onScroll);
  }, []);

  const jump = (id: string) => document.getElementById(`sec-${id}`)?.scrollIntoView({ behavior: "smooth", block: "start" });

  return (
    <div ref={scroller} className="min-h-0 flex-1 page-scroll overflow-y-auto">
      <div className="mx-auto grid max-w-6xl gap-8 px-5 py-7 md:grid-cols-[150px_minmax(0,1fr)] md:px-8">
        <nav className="sticky top-7 hidden h-fit space-y-0.5 md:block">
          {SECTIONS.map((s) => (
            <button
              key={s.id}
              type="button"
              onClick={() => jump(s.id)}
              className={cx(
                "flex w-full items-center justify-between rounded-lg px-3 py-1.5 text-left text-[13.5px] transition",
                active === s.id ? "bg-hover font-medium text-fg" : "text-muted hover:bg-hover/60 hover:text-fg",
              )}
            >
              {s.label}
              {s.id === "abilities" && <span className="text-xs font-normal text-faint">{enabled}</span>}
            </button>
          ))}
        </nav>
        <div className="min-w-0 space-y-10">
          <Section id="basics" title="基本信息">
            <Card className="space-y-4 px-5 py-5">
              <Field label="名称">
                <Input value={d.name} onChange={(e) => setD({ ...d, name: e.target.value })} maxLength={40} placeholder="比如：HR 助手" />
              </Field>
              <Field label="描述" hint="员工在网页里选智能体时看到">
                <Input value={d.description} onChange={(e) => setD({ ...d, description: e.target.value })} maxLength={200} placeholder="比如：回答考勤、报销、入职相关的问题" />
              </Field>
            </Card>
          </Section>
          <Section id="look" title="形象" desc="员工在网页里看到的样子，会跟着它正在做的事动起来">
            <Card className="px-5 py-5">
              <PersonaPicker value={d.persona} onChange={(persona) => setD({ ...d, persona })} name={d.name} taken={taken} />
            </Card>
          </Section>
          <Section id="prompt" title="提示词" desc="告诉它是谁、怎么回答、有什么规矩" aside={`${d.systemPrompt.length} 字`}>
            <Textarea
              aria-label="提示词"
              value={d.systemPrompt}
              onChange={(e) => setD({ ...d, systemPrompt: e.target.value })}
              className="h-[62vh] min-h-[320px] resize-y px-4 py-3.5 font-mono text-[13px] leading-relaxed"
            />
          </Section>
          <Section id="model" title="模型">
            <Card className="px-5 py-5">
              <ModelPicker value={d.model} defaultModel={defaultModel} onChange={(model) => setD({ ...d, model })} />
            </Card>
          </Section>
          <Section id="abilities" title="能力" desc="打开的能力智能体才能用。标「需确认」的会影响别人或改动数据，执行前要发起人确认">
            {enabled > 40 && <p className="mb-3 rounded-lg bg-warn/10 px-3 py-2 text-xs text-warn">打开的能力超过 40 项，模型更难选对。建议只留这个智能体用得上的。</p>}
            <Abilities d={d} setD={setD} groups={groups} />
          </Section>
          <Section id="limits" title="限制">
            <Card className="px-5 py-5">
              <Field label="每次回复最多步数" hint="一步是调用一次模型。剩 5 步时提醒它收尾，用完时它汇报做到哪了再停下。做文件、查资料要的步数多，5 到 200 之间">
                <Input
                  type="number"
                  min={5}
                  max={200}
                  className="max-w-[160px]"
                  value={Number.isNaN(d.maxTurns) ? "" : d.maxTurns}
                  onChange={(e) => setD({ ...d, maxTurns: Number.parseInt(e.target.value, 10) })}
                />
              </Field>
            </Card>
          </Section>
        </div>
      </div>
    </div>
  );
}

function Section({ id, title, desc, aside, children }: { id: string; title: string; desc?: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section id={`sec-${id}`} className="scroll-mt-7">
      <div className="mb-3">
        <div className="flex items-baseline gap-2">
          <h2 className="text-[16px] font-semibold">{title}</h2>
          {aside && <span className="ml-auto text-xs text-faint">{aside}</span>}
        </div>
        {desc && <p className="mt-1 text-[13px] text-muted">{desc}</p>}
      </div>
      {children}
    </section>
  );
}

function Abilities({ d, setD, groups }: { d: Draft; setD: (d: Draft) => void; groups: ToolGroup[] }) {
  const set = (names: string[], on: boolean) => setD({ ...d, tools: on ? [...new Set([...d.tools, ...names])] : d.tools.filter((t) => !names.includes(t)) });
  const computer = groups.flatMap((g) => g.tools).find((t) => t.name === COMPUTER);
  const rest = groups.map((g) => ({ ...g, tools: g.tools.filter((t) => t.name !== COMPUTER) })).filter((g) => g.tools.length > 0);
  // The general group, then the computer, then Feishu and the connectors.
  const [first, ...others] = rest;
  return (
    <div className="space-y-3">
      {first && <Group g={first} tools={d.tools} set={set} />}
      {computer && <ComputerCard d={d} setD={setD} description={computer.description} />}
      {others.map((g) => (
        <Group key={g.id} g={g} tools={d.tools} set={set} />
      ))}
    </div>
  );
}

function Group({ g, tools, set }: { g: ToolGroup; tools: string[]; set: (names: string[], on: boolean) => void }) {
  const names = g.tools.map((t) => t.name);
  const on = names.filter((n) => tools.includes(n)).length;
  // Connectors nobody turned on stay folded; the built-in groups are open.
  const [open, setOpen] = useState(!g.connector || on > 0);
  const all = on === names.length;
  return (
    <Card className="overflow-hidden p-0">
      <div className="flex items-center gap-3 px-4 py-3">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className="flex min-w-0 flex-1 items-center gap-3 rounded-lg text-left outline-none focus-visible:ring-2 focus-visible:ring-accent/40"
        >
          {g.mark ? (
            <ConnectorMark template={g.mark.template} iconUrl={g.mark.iconUrl} size="h-8 w-8 rounded-[9px]" />
          ) : (
            <span className="grid h-8 w-8 shrink-0 place-items-center rounded-[9px] bg-sunken text-[13px] font-medium text-muted">{g.title.slice(0, 1)}</span>
          )}
          <span className="min-w-0">
            <span className="block text-[14px] font-medium">{g.title}</span>
            <span className="block truncate text-xs text-faint">
              {on === 0 ? "都没打开" : on === names.length ? `${names.length} 项都打开了` : `${names.length} 项里打开了 ${on} 项`}
              {g.note && ` · ${g.note}`}
            </span>
          </span>
          <ChevronDown className={cx("ml-auto h-4 w-4 shrink-0 text-faint transition-transform", !open && "-rotate-90")} />
        </button>
        {/* Turns the whole group on or off; a partly-on group reads as off, so a click opens the rest. Opening it shows
            what was turned on. */}
        <Switch
          checked={all}
          label={all ? `关闭${g.title}的全部能力` : `打开${g.title}的全部能力`}
          onChange={(v) => {
            set(names, v);
            if (v) setOpen(true);
          }}
        />
      </div>
      {open && (
        <ul className="divide-y divide-line border-t border-line">
          {g.tools.map((t) => (
            <li key={t.name}>
              <label className="flex cursor-pointer items-center gap-3 px-4 py-2.5 hover:bg-sunken/50">
                <span className="min-w-0 flex-1">
                  <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[13.5px]">
                    {t.label}
                    {t.confirm && <Badge tone="warn">需确认</Badge>}
                    {t.identity && <span className="text-xs text-faint">{t.identity}</span>}
                  </span>
                  <span className="mt-0.5 line-clamp-2 block text-xs leading-relaxed text-muted" title={t.description}>
                    {t.description}
                  </span>
                </span>
                <Switch checked={tools.includes(t.name)} label={t.label} onChange={(v) => set([t.name], v)} />
              </label>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

/** The computer: switched on like any ability, and set up right below it. */
function ComputerCard({ d, setD, description }: { d: Draft; setD: (d: Draft) => void; description: string }) {
  const on = d.tools.includes(COMPUTER);
  return (
    <Card className={cx("overflow-hidden p-0 transition-colors", on && "border-accent/40")}>
      <label className="flex cursor-pointer items-center gap-3 px-4 py-3">
        <span className="grid h-8 w-8 shrink-0 place-items-center rounded-[9px] bg-violet-500/12 text-violet-600 dark:text-violet-300">
          <Monitor className="h-4 w-4" />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block text-[14px] font-medium">电脑</span>
          <span className="line-clamp-2 block text-xs leading-relaxed text-faint" title={description}>
            {description}
          </span>
        </span>
        <Switch checked={on} label="电脑" onChange={(v) => setD({ ...d, tools: v ? [...d.tools, COMPUTER] : d.tools.filter((t) => t !== COMPUTER) })} />
      </label>
      {on && (
        <div className="space-y-5 border-t border-line bg-sunken/40 px-4 py-4">
          <ComputerPicker value={d.computer} onChange={(computer) => setD({ ...d, computer })} />
          <SkillPicker value={d.skills} onChange={(skills) => setD({ ...d, skills })} />
        </div>
      )}
    </Card>
  );
}

/** The agent's model: the deployment's default, or one of its own (with the same API key). */
function ModelPicker({ value, defaultModel, onChange }: { value: ModelConfig | null; defaultModel?: ModelConfig; onChange: (m: ModelConfig | null) => void }) {
  const custom = value !== null;
  const set = (patch: Partial<ModelConfig>) => onChange({ ...(value ?? { provider: defaultModel?.provider ?? "", model: "" }), ...patch });
  // A look at the default does not lose what was typed for the agent's own model.
  const last = useRef<ModelConfig | null>(value);
  if (value) last.current = value;
  return (
    <div>
      <Segmented<"default" | "custom">
        aria-label="模型"
        value={custom ? "custom" : "default"}
        onChange={(v) =>
          onChange(
            v === "default"
              ? null
              : (last.current ?? { api: defaultModel?.api, provider: defaultModel?.provider ?? "", model: defaultModel?.model ?? "", baseUrl: defaultModel?.baseUrl, vision: defaultModel?.vision }),
          )
        }
        options={[
          { value: "default", label: "默认" },
          { value: "custom", label: "单独指定" },
        ]}
      />
      {!custom ? (
        <p className="mt-2 text-xs text-faint">
          {defaultModel
            ? `${defaultModel.model}${defaultModel.vision ? " · 能看图" : " · 不能看图"} · 上下文 ${tokensText(defaultModel.contextWindow, 128_000)} · 整理上限 ${tokensText(defaultModel.compactLimit, 200_000)}`
            : "部署时配置的模型"}
        </p>
      ) : (
        <div className="mt-4 space-y-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label="服务商" hint="如 deepseek、openai、anthropic、google">
              <Input value={value.provider} onChange={(e) => set({ provider: e.target.value })} />
            </Field>
            <Field label="模型名">
              <Input value={value.model} onChange={(e) => set({ model: e.target.value })} placeholder="如 deepseek-v4-pro" />
            </Field>
            <Field label="接口地址" hint="留空用服务商的默认地址">
              <Input value={value.baseUrl ?? ""} onChange={(e) => set({ baseUrl: e.target.value || undefined })} />
            </Field>
            <Field label="接口协议" hint="留空按服务商推断">
              <Select
                value={value.api || "auto"}
                onChange={(v) => set({ api: v === "auto" ? undefined : v })}
                options={[
                  { value: "auto", label: "自动" },
                  { value: "openai", label: "OpenAI 兼容" },
                  { value: "anthropic", label: "Anthropic" },
                  { value: "google", label: "Gemini" },
                ]}
              />
            </Field>
            <TokensField
              label="上下文窗口"
              hint="单位 token。留空时已知的模型用实测值，其他按 128K"
              placeholder="128000"
              value={value.contextWindow}
              onChange={(n) => set({ contextWindow: n })}
            />
            <TokensField
              label="整理上限"
              hint="对话长到这里就整理成摘要，留空按 20 万。擅长长上下文的模型可以调大"
              placeholder="200000"
              value={value.compactLimit}
              onChange={(n) => set({ compactLimit: n })}
            />
          </div>
          <label className="flex cursor-pointer items-start gap-2.5">
            <Checkbox checked={!!value.vision} onChange={(v) => set({ vision: v })} className="mt-0.5" />
            <span className="text-sm">
              能看图
              <span className="block text-xs text-faint">模型支持图片输入时打开：它能查看图片，并把做好的 PPT、文档渲染成图片自己检查</span>
            </span>
          </label>
          <p className="text-xs text-faint">调用时使用部署配置的 API Key，请选同一家服务商的模型。</p>
        </div>
      )}
    </div>
  );
}

const tokensText = (n: number | undefined, fallback: number) => `${Math.round((n || fallback) / 1000)}K`;

function TokensField({ label, hint, placeholder, value, onChange }: { label: string; hint: string; placeholder: string; value?: number; onChange: (n?: number) => void }) {
  return (
    <Field label={label} hint={hint}>
      <Input
        type="number"
        min={8000}
        step={1000}
        value={value ?? ""}
        placeholder={placeholder}
        onChange={(e) => {
          const n = Number.parseInt(e.target.value, 10);
          onChange(Number.isFinite(n) && n > 0 ? n : undefined);
        }}
      />
    </Field>
  );
}

type Net = "default" | "open" | "allowlist" | "closed";
const NET_LABEL: Record<string, string> = { open: "开放", allowlist: "白名单", closed: "关闭" };

/** Spec and network of the agent's sandbox; empty means the sandbox page's defaults. */
function ComputerPicker({ value, onChange }: { value: AgentComputer | null; onChange: (v: AgentComputer | null) => void }) {
  const { data } = useSandbox();
  const st = data?.settings;
  const specs = st?.specs ?? [];
  const [domains, setDomains] = useState((value?.allowDomains ?? []).join("\n"));
  // Follow the draft when it changes from outside (discarding edits), not while the admin types.
  const parsed = (t: string) => t.split(/[\s,，]+/).filter(Boolean).join(",");
  const stored = (value?.allowDomains ?? []).join(",");
  useEffect(() => {
    if (parsed(domains) !== stored) setDomains((value?.allowDomains ?? []).join("\n"));
  }, [stored]);
  const lostSpec = !!st && !!value?.spec && !specs.some((s) => s.template === value.spec);
  const set = (patch: Partial<AgentComputer>) => {
    const next = { ...(value ?? {}), ...patch };
    if (!next.spec) delete next.spec;
    if (!next.network) delete (next as Partial<AgentComputer>).network;
    if (next.network !== "allowlist") delete next.allowDomains;
    onChange(next.spec || next.network ? next : null);
  };
  const defSpec = specs.find((s) => s.template === st?.template);
  return (
    <div className="grid gap-x-4 gap-y-4 sm:grid-cols-[72px_minmax(0,1fr)] sm:items-center">
      {st && !st.enabled && (
        <p className="rounded-lg bg-warn/10 px-3 py-2 text-xs text-warn sm:col-span-2">
          沙箱还没有启用，电脑暂时用不了。去
          <a href="/admin/sandbox" onClick={linkClick("/admin/sandbox")} className="mx-0.5 underline">
            沙箱
          </a>
          页启用
        </p>
      )}
      <span className="text-[13px] text-muted">规格</span>
      <div>
        <Select
          aria-label="规格"
          disabled={!st}
          placeholder="正在读取…"
          value={value?.spec && specs.some((s) => s.template === value.spec) ? value.spec : "default"}
          onChange={(v) => set({ spec: v === "default" ? undefined : v })}
          options={[
            { value: "default", label: `默认${defSpec ? `（${defSpec.name}）` : ""}` },
            ...specs.map((s) => ({ value: s.template, label: s.name, hint: s.description || s.template })),
          ]}
          className="min-w-[220px]"
        />
        {lostSpec && <p className="mt-1.5 text-xs text-warn">原来选的规格已经删除，现在用默认规格</p>}
        {st && specs.length === 0 && (
          <p className="mt-1.5 text-xs text-faint">
            还没有设置规格，用默认模板。在
            <a href="/admin/sandbox" onClick={linkClick("/admin/sandbox")} className="mx-0.5 text-accent hover:underline">
              沙箱 → 规格
            </a>
            里添加
          </p>
        )}
      </div>
      <span className="text-[13px] text-muted">网络</span>
      <div>
        <Segmented<Net>
          aria-label="网络"
          value={value?.network ?? "default"}
          onChange={(v) => set(v === "default" ? { network: undefined } : { network: v, allowDomains: v === "allowlist" ? domains.split(/[\s,，]+/).filter(Boolean) : undefined })}
          options={[
            { value: "default", label: `默认${st ? `（${NET_LABEL[st.network]}）` : ""}` },
            { value: "open", label: "开放" },
            { value: "allowlist", label: "白名单" },
            { value: "closed", label: "关闭" },
          ]}
        />
        <p className="mt-1.5 text-xs text-faint">沙箱自己访问外部的范围；任何模式下都访问不到内网</p>
      </div>
      {value?.network === "allowlist" && (
        <>
          <span className="self-start pt-2 text-[13px] text-muted">域名</span>
          <Textarea
            aria-label="允许访问的域名"
            value={domains}
            onChange={(e) => {
              setDomains(e.target.value);
              set({ allowDomains: e.target.value.split(/[\s,，]+/).filter(Boolean) });
            }}
            rows={3}
            placeholder={"每行一个，比如\npypi.org\n*.example.com"}
            className="font-mono text-[13px]"
          />
        </>
      )}
    </div>
  );
}

/** Which skills the agent's computer gets: all enabled ones (also those installed later), or a chosen few. */
function SkillPicker({ value, onChange }: { value: string[] | null; onChange: (v: string[] | null) => void }) {
  const { data: skills } = useSkills();
  const usable = (skills ?? []).filter((s) => s.enabled);
  const all = value === null;
  const shown = all ? usable : usable.filter((s) => value.includes(s.name));
  // Chosen once but now switched off or removed: listed so they can be taken off.
  const stale = all || !skills ? [] : value.filter((n) => !usable.some((s) => s.name === n));
  if (!skills) return <Loading className="h-20" />;
  return (
    <div className="grid gap-x-4 gap-y-2 sm:grid-cols-[72px_minmax(0,1fr)]">
      <span className="pt-1 text-[13px] text-muted">技能</span>
      <div>
        <Segmented<"all" | "some">
          aria-label="技能范围"
          value={all ? "all" : "some"}
          onChange={(v) => onChange(v === "all" ? null : usable.map((s) => s.name))}
          options={[
            { value: "all", label: "全部已启用的" },
            { value: "some", label: "指定" },
          ]}
        />
        {usable.length === 0 ? (
          <p className="mt-2 text-xs text-faint">
            还没有启用的技能，在
            <a href="/admin/skills" onClick={linkClick("/admin/skills")} className="mx-0.5 text-accent hover:underline">
              技能
            </a>
            页安装
          </p>
        ) : all ? (
          <>
            <div className="mt-3 flex flex-wrap gap-1.5">
              {shown.map((s) => (
                <SkillChip key={s.name} s={s} />
              ))}
            </div>
            <p className="mt-2 text-xs text-faint">以后新装、新启用的技能也会自动给它用</p>
          </>
        ) : (
          <div className="mt-3 grid gap-1.5 sm:grid-cols-2">
            {usable.map((s) => {
              const l = look(s);
              const checked = value.includes(s.name);
              return (
                <label
                  key={s.name}
                  className={cx("flex cursor-pointer items-center gap-2.5 rounded-xl border px-2.5 py-2 transition", checked ? "border-line-strong bg-panel" : "border-line hover:bg-panel/60")}
                >
                  <Checkbox checked={checked} onChange={(v) => onChange(v ? [...value, s.name] : value.filter((n) => n !== s.name))} />
                  <SkillIcon icon={l.icon} category={l.category} size="sm" />
                  <span className="min-w-0">
                    <span className="block truncate text-[13px]">{l.title}</span>
                    <span className="block truncate text-[11.5px] text-faint">{l.summary}</span>
                  </span>
                </label>
              );
            })}
            {stale.map((n) => (
              <label key={n} className="flex cursor-pointer items-center gap-2.5 rounded-xl border border-dashed border-line px-2.5 py-2 text-faint">
                <Checkbox checked onChange={() => onChange(value!.filter((x) => x !== n))} />
                <span className="min-w-0">
                  <span className="block truncate font-mono text-[12.5px]">{n}</span>
                  <span className="block text-[11.5px]">已停用或删除，取消勾选可移除</span>
                </span>
              </label>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

function SkillChip({ s }: { s: Parameters<typeof look>[0] }) {
  const l = look(s);
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border border-line bg-panel py-0.5 pr-2.5 pl-1 text-[12.5px]">
      <SkillIcon icon={l.icon} category={l.category} size="xs" />
      {l.title}
    </span>
  );
}
