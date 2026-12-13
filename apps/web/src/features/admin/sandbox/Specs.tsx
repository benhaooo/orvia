import { useState } from "react";

import { fmtTime } from "@/lib/format";
import {
  Badge,
  Button,
  Card,
  CopyButton,
  Dialog,
  Failed,
  Field,
  IconButton,
  Input,
  Loading,
  Menu,
  MenuItem,
  Select,
  Tooltip,
  confirmDialog,
  toast,
} from "@/ui";
import { Cpu, More, Pencil, Plus, Refresh, Trash } from "@/ui/icons";

import { useAgents, useSandboxTemplates, useSaveSpecs } from "../api";
import { TabIntro } from "./parts";
import type { CubeTemplate, SandboxSettings, Spec } from "./types";

const nameOf = (t: CubeTemplate) => t.aliases?.[0] || t.templateID;
const matches = (t: CubeTemplate, template: string) =>
  t.templateID === template || (t.aliases ?? []).includes(template);

function size(t?: CubeTemplate) {
  if (!t || (!t.cpu && !t.memoryMB)) return [];
  const cpu = t.cpu ? `${t.cpu % 1000 === 0 ? t.cpu / 1000 : (t.cpu / 1000).toFixed(1)} 核` : "";
  const mem = t.memoryMB
    ? t.memoryMB >= 1024
      ? `${(t.memoryMB / 1024).toFixed(t.memoryMB % 1024 ? 1 : 0)} GB`
      : `${t.memoryMB} MB`
    : "";
  return [cpu, mem].filter(Boolean);
}

export function Specs({ settings }: { settings: SandboxSettings }) {
  const { data: templates, error, refetch, isFetching } = useSandboxTemplates(!!settings.apiUrl);
  const { data: agents } = useAgents();
  const save = useSaveSpecs();
  const [editing, setEditing] = useState<{ spec: Spec; index: number } | null>(null);
  const [help, setHelp] = useState(false);
  const specs = settings.specs;
  const tpl = (template: string) => templates?.find((t) => matches(t, template));
  const users = (template: string) =>
    (agents ?? []).filter(
      (a) =>
        a.tools.includes("computer") &&
        (a.computer?.spec && specs.some((s) => s.template === a.computer?.spec)
          ? a.computer.spec
          : settings.template) === template,
    ).length;

  const commit = (list: Spec[], def = settings.template, done = "已保存") =>
    save.mutate(
      { specs: list, default: def },
      { onSuccess: () => toast(done), onError: (e) => toast(e.message, "error") },
    );
  const add = (template = "") =>
    setEditing({ spec: { template, name: "", description: "" }, index: -1 });

  return (
    <>
      <TabIntro
        actions={
          <Button size="sm" icon={<Plus className="h-4 w-4" />} onClick={() => add()}>
            添加规格
          </Button>
        }
      >
        智能体可以选的电脑配置，每个规格对应沙箱服务上的一个模板。CPU、内存和预装软件在构建模板时就定好了。
      </TabIntro>
      {error && (
        <p className="mb-3 rounded-lg bg-warn/10 px-3 py-2 text-[13px] text-warn">
          读取沙箱服务的模板失败：{error.message}
        </p>
      )}
      <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
        {specs.length === 0 ? (
          <SpecCard
            name="默认模板"
            template={settings.template}
            t={tpl(settings.template)}
            isDefault
            users={users(settings.template)}
            desc="还没有设置规格，所有智能体都用这个模板"
          />
        ) : (
          specs.map((s, i) => (
            <SpecCard
              key={s.template}
              name={s.name}
              desc={s.description}
              template={s.template}
              t={tpl(s.template)}
              missing={!!templates && !tpl(s.template)}
              isDefault={s.template === settings.template}
              users={users(s.template)}
              menu={
                <Menu
                  align="end"
                  trigger={
                    <IconButton label="更多" className="-my-1 -mr-1 h-8 w-8">
                      <More className="h-4 w-4" />
                    </IconButton>
                  }
                >
                  <MenuItem
                    icon={<Pencil className="h-4 w-4" />}
                    onSelect={() => setEditing({ spec: s, index: i })}
                  >
                    编辑
                  </MenuItem>
                  {s.template !== settings.template && (
                    <MenuItem
                      icon={<Cpu className="h-4 w-4" />}
                      onSelect={() => commit(specs, s.template, `已设为默认：${s.name}`)}
                    >
                      设为默认
                    </MenuItem>
                  )}
                  <MenuItem
                    danger
                    icon={<Trash className="h-4 w-4" />}
                    onSelect={() =>
                      setTimeout(async () => {
                        const ok = await confirmDialog({
                          title: `删除规格「${s.name}」？`,
                          body: "选了它的智能体改用默认规格。沙箱服务上的模板不受影响。",
                          confirmLabel: "删除",
                          danger: true,
                        });
                        if (ok)
                          commit(
                            specs.filter((_, j) => j !== i),
                            s.template === settings.template
                              ? (specs.find((_, j) => j !== i)?.template ?? "")
                              : settings.template,
                            "已删除",
                          );
                      })
                    }
                  >
                    删除
                  </MenuItem>
                </Menu>
              }
            />
          ))
        )}
        <button
          type="button"
          onClick={() => setHelp(true)}
          className="rounded-2xl border border-dashed border-line-strong px-5 py-4 text-left transition hover:bg-sunken/50"
        >
          <div className="text-[14px] font-medium">想要更大的内存，或别的预装软件？</div>
          <p className="mt-1 text-[13px] leading-relaxed text-muted">
            先在沙箱服务所在的服务器上构建新模板，构建好后会出现在下面的模板列表里，再添加成规格。
          </p>
          <span className="mt-2 inline-block text-[13px] text-accent">怎么构建模板</span>
        </button>
      </div>

      <div className="mt-8 mb-3 flex items-end gap-3">
        <div className="min-w-0 flex-1">
          <h3 className="mb-1 text-[14px] font-medium">沙箱服务上的模板</h3>
          <p className="text-[13px] text-muted">模板只能在服务器上构建和删除，这里看用上了哪些</p>
        </div>
        {settings.apiUrl && (
          <Button
            size="sm"
            variant="ghost"
            icon={<Refresh className="h-4 w-4" />}
            loading={isFetching}
            onClick={() => void refetch()}
          >
            刷新
          </Button>
        )}
      </div>
      <Card className="overflow-hidden p-0">
        {!settings.apiUrl ? (
          <p className="px-4 py-8 text-center text-sm text-faint">
            还没有配置沙箱服务，在「设置」里填写
          </p>
        ) : !templates ? (
          error ? (
            <Failed error={error} onRetry={() => void refetch()} className="h-28" />
          ) : (
            <Loading className="h-24" />
          )
        ) : templates.length === 0 ? (
          <p className="px-4 py-8 text-center text-sm text-faint">沙箱服务上还没有模板</p>
        ) : (
          <ul className="divide-y divide-line">
            {templates.map((t) => {
              const used =
                specs.find((s) => matches(t, s.template)) ??
                (specs.length === 0 && matches(t, settings.template) ? { name: "默认模板" } : null);
              return (
                <li
                  key={t.templateID}
                  className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3"
                >
                  <span className="font-mono text-[13px]">{nameOf(t)}</span>
                  <span className="text-xs text-faint">
                    {[...size(t), `${fmtTime(t.createdAt)} 创建`].join(" · ")}
                  </span>
                  {t.status !== "READY" && <Badge tone="warn">{t.status}</Badge>}
                  <span className="ml-auto text-[13px]">
                    {used ? (
                      <span className="text-muted">用作「{used.name}」</span>
                    ) : (
                      <Button
                        size="sm"
                        disabled={t.status !== "READY"}
                        title={t.status !== "READY" ? "模板还没准备好" : undefined}
                        onClick={() => add(nameOf(t))}
                      >
                        添加为规格
                      </Button>
                    )}
                  </span>
                </li>
              );
            })}
          </ul>
        )}
      </Card>

      <SpecDialog
        editing={editing}
        templates={templates}
        templatesError={error}
        taken={specs.filter((_, i) => i !== editing?.index).map((s) => s.template)}
        saving={save.isPending}
        onHelp={() => setHelp(true)}
        onClose={() => setEditing(null)}
        onSave={(spec) => {
          const list =
            editing!.index < 0
              ? [...specs, spec]
              : specs.map((s, i) => (i === editing!.index ? spec : s));
          // 新增首个规格时自动设为默认；修改当前默认规格的模板时，保持它继续作为默认规格。
          const wasDefault =
            editing!.index >= 0 && specs[editing!.index].template === settings.template;
          const def = specs.length === 0 || wasDefault ? spec.template : settings.template;
          save.mutate(
            { specs: list, default: def },
            {
              onSuccess: () => {
                toast("已保存");
                setEditing(null);
              },
              onError: (e) => toast(e.message, "error"),
            },
          );
        }}
      />
      <BuildHelp open={help} onClose={() => setHelp(false)} />
    </>
  );
}

function SpecCard({
  name,
  desc,
  template,
  t,
  missing,
  isDefault,
  users,
  menu,
}: {
  name: string;
  desc: string;
  template: string;
  t?: CubeTemplate;
  missing?: boolean;
  isDefault?: boolean;
  users: number;
  menu?: React.ReactNode;
}) {
  return (
    <Card className="flex flex-col px-5 py-4">
      <div className="flex items-center gap-2">
        <span className="grid h-8 w-8 shrink-0 place-items-center rounded-[9px] bg-sunken text-muted">
          <Cpu className="h-4 w-4" />
        </span>
        <Tooltip content={name}>
          <span className="min-w-0 truncate text-[15px] font-medium">{name}</span>
        </Tooltip>
        {isDefault && <Badge tone="accent">默认</Badge>}
        {missing && <Badge tone="warn">模板不存在</Badge>}
        {t && t.status !== "READY" && <Badge tone="warn">{t.status}</Badge>}
        <span className="ml-auto">{menu}</span>
      </div>
      <p className="mt-2 min-h-[20px] text-[13px] text-muted">
        {desc || <span className="text-faint">没有说明</span>}
      </p>
      <div className="mt-3 flex flex-wrap gap-1.5">
        {size(t).map((x) => (
          <span key={x} className="rounded-full bg-sunken px-2.5 py-0.5 text-xs text-muted">
            {x}
          </span>
        ))}
        <span className="rounded-full bg-sunken px-2.5 py-0.5 text-xs text-muted">
          {users > 0 ? `${users} 个智能体在用` : "没有智能体在用"}
        </span>
      </div>
      <div className="mt-auto pt-3 font-mono text-xs text-faint">{template || "—"}</div>
    </Card>
  );
}

function SpecDialog({
  editing,
  templates,
  templatesError,
  taken,
  saving,
  onHelp,
  onClose,
  onSave,
}: {
  editing: { spec: Spec; index: number } | null;
  templates?: CubeTemplate[];
  templatesError: Error | null;
  taken: string[];
  saving: boolean;
  onHelp: () => void;
  onClose: () => void;
  onSave: (s: Spec) => void;
}) {
  const [s, setS] = useState<Spec>({ template: "", name: "", description: "" });
  const [opened, setOpened] = useState<typeof editing>(null);
  if (editing !== opened) {
    setOpened(editing);
    if (editing) setS(editing.spec);
  }
  const options = (templates ?? [])
    .filter((t) => !taken.includes(nameOf(t)) && (t.status === "READY" || nameOf(t) === s.template))
    .map((t) => ({
      value: nameOf(t),
      label: nameOf(t),
      hint: [...size(t), t.status === "READY" ? null : t.status, `创建于 ${fmtTime(t.createdAt)}`]
        .filter(Boolean)
        .join(" · "),
    }));
  if (s.template && !options.some((o) => o.value === s.template))
    options.unshift({ value: s.template, label: s.template, hint: "" });
  // 仅在模板列表已加载且确实无可选模板时才提示“无可用模板”；加载中或加载失败时分别展示对应状态。
  const none = !!templates && options.length === 0;
  const changesDefault = !!editing && editing.index >= 0 && editing.spec.template !== s.template;

  return (
    <Dialog
      open={!!editing}
      onOpenChange={(o) => !o && onClose()}
      title={editing && editing.index >= 0 ? "编辑规格" : "添加规格"}
      description="从沙箱服务上的模板里选一个，起个大家看得懂的名字"
      footer={
        none ? (
          <>
            <Button onClick={onClose}>关闭</Button>
            <Button
              variant="primary"
              onClick={() => {
                onClose();
                onHelp();
              }}
            >
              怎么构建模板
            </Button>
          </>
        ) : (
          <>
            <Button onClick={onClose}>取消</Button>
            <Button
              variant="primary"
              loading={saving}
              disabled={!s.template || !s.name.trim()}
              onClick={() =>
                onSave({ ...s, name: s.name.trim(), description: s.description.trim() })
              }
            >
              保存
            </Button>
          </>
        )
      }
    >
      {!templates ? (
        templatesError ? (
          <Failed error={templatesError} className="h-28" />
        ) : (
          <Loading className="h-28" />
        )
      ) : none ? (
        <div className="rounded-xl bg-sunken px-4 py-4 text-[13.5px] leading-relaxed text-muted">
          沙箱服务上的模板{templates.length > 0 ? "都已经用作规格了（或还没准备好）" : "还没有"}
          。要新的规格，先在服务器上构建一个新模板（可以换
          CPU、内存或预装软件），构建好后回到这里添加。
        </div>
      ) : (
        <div className="space-y-4">
          <Field
            label="模板"
            hint={
              changesDefault ? "换了模板后，用这个规格的智能体下次对话会换一台新的电脑" : undefined
            }
          >
            <Select
              value={s.template || undefined}
              placeholder="选择模板"
              onChange={(v) => setS({ ...s, template: v })}
              options={options}
              className="w-full"
            />
          </Field>
          <Field label="名称" hint="比如：标准、大内存、数据分析">
            <Input
              value={s.name}
              onChange={(e) => setS({ ...s, name: e.target.value })}
              maxLength={20}
            />
          </Field>
          <Field label="说明" hint="选规格时看到，写适合做什么">
            <Input
              value={s.description}
              onChange={(e) => setS({ ...s, description: e.target.value })}
              maxLength={200}
              placeholder="比如：日常做 PPT、文档"
            />
          </Field>
        </div>
      )}
    </Dialog>
  );
}

const STEPS: { title: string; body: string; code?: string }[] = [
  {
    title: "改镜像",
    body: "预装软件写在代码仓库的 apps/sandbox/Dockerfile 里。只想换 CPU 或内存，可以跳过这一步。",
  },
  {
    title: "构建镜像，推到服务器本机的临时仓库",
    body: "在沙箱服务所在的服务器上执行：",
    code: "docker run -d --name tmp-registry -p 127.0.0.1:5000:5000 registry:2\ndocker build -t 127.0.0.1:5000/orvia-sandbox:6 apps/sandbox\ndocker push 127.0.0.1:5000/orvia-sandbox:6",
  },
  {
    title: "创建模板",
    body: "--cpu 是千分之一核（2000 = 2 核），--memory 是 MB；--envd-path 填沙箱服务自带的 envd 路径：",
    code: "cubemastercli tpl create-from-image --image 127.0.0.1:5000/orvia-sandbox:6 \\\n  --alias orvia-sandbox-6 --cpu 2000 --memory 2048 --writable-layer-size 2Gi \\\n  --enable-inject-envd --envd-path <envd 路径>\ncubemastercli tpl status --job-id <上一步输出的 job id>",
  },
  {
    title: "回到这里添加规格",
    body: "状态变成 READY 后，模板会出现在「沙箱服务上的模板」里，点「添加为规格」。确认能用后删掉临时仓库和镜像，节省磁盘。",
  },
];

function BuildHelp({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      width="w-[min(640px,calc(100vw-32px))]"
      title="怎么构建模板"
      description="以 CubeSandbox 为例；详细说明见代码仓库的 docs/development.md"
      footer={<Button onClick={onClose}>知道了</Button>}
    >
      <ol className="space-y-4">
        {STEPS.map((s, i) => (
          <li key={s.title} className="flex gap-3">
            <span className="grid h-6 w-6 shrink-0 place-items-center rounded-full bg-sunken text-xs font-medium text-muted">
              {i + 1}
            </span>
            <div className="min-w-0 flex-1">
              <div className="text-[14px] font-medium">{s.title}</div>
              <p className="mt-0.5 text-[13px] leading-relaxed text-muted">{s.body}</p>
              {s.code && (
                <div className="relative mt-2">
                  <pre className="overflow-x-auto rounded-lg bg-sunken py-2.5 pr-10 pl-3 font-mono text-[12px] leading-relaxed">
                    {s.code}
                  </pre>
                  <CopyButton
                    value={s.code}
                    label="复制命令"
                    className="absolute top-1.5 right-1.5"
                  />
                </div>
              )}
            </div>
          </li>
        ))}
      </ol>
      <p className="mt-5 text-xs text-faint">
        系统盘用量超过 80% 时沙箱服务会拒绝新建沙箱，磁盘紧时先删掉不用的旧模板。
      </p>
    </Dialog>
  );
}
