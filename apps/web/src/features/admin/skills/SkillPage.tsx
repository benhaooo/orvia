import { useState, type ReactNode } from "react";

import { useLeaveGuard } from "@/app/leave";
import { linkClick, navigate } from "@/app/router";
import { PaneHeader } from "@/layout/PaneHeader";
import { fmtNum, fmtTime } from "@/lib/format";
import {
  Badge,
  Button,
  Card,
  Checkbox,
  Dialog,
  Field,
  IconButton,
  Input,
  Loading,
  Menu,
  MenuItem,
  Select,
  Switch,
  Textarea,
  Tooltip,
  confirmDialog,
  cx,
  toast,
  Failed,
} from "@/ui";
import { External, More, Pencil, Refresh, Sparkles, Spinner, Trash } from "@/ui/icons";

import {
  useDeleteSkill,
  useRewriteSkillProfile,
  useSetSkillAgents,
  useSetSkillProfile,
  useSkill,
  useToggleSkill,
  useUpdateSkill,
} from "../api";
import type { SkillDetail, SkillProfile } from "../sandbox/types";
import { LicenseBadge, sourceLink } from "./AddSkills";
import { CATEGORIES, ICONS, SkillIcon, categoryLabel, look } from "./look";
import { SkillFiles } from "./SkillFiles";

const size = (n: number) =>
  n < 1024
    ? `${n} B`
    : n < 1 << 20
      ? `${(n / 1024).toFixed(1)} KB`
      : `${(n / (1 << 20)).toFixed(1)} MB`;

export function SkillPage({ name }: { name: string }) {
  const { data: d, error, refetch } = useSkill(name);
  const toggle = useToggleSkill();
  const update = useUpdateSkill();
  const remove = useDeleteSkill();
  const rewrite = useRewriteSkillProfile(name);
  const [editing, setEditing] = useState(false);
  // 每次打开编辑框都从最新的技能信息开始，打开期间后台刷新不覆盖正在输入的内容。
  const [editKey, setEditKey] = useState(0);
  const [raw, setRaw] = useState(false);
  const link = d && sourceLink(d);
  const l = d && look(d);

  async function del() {
    if (!d || !l) return;
    const ok = await confirmDialog({
      title: `删除技能「${l.title}」？`,
      body: "智能体以后不能再用它。需要时可以重新安装。",
      confirmLabel: "删除",
      danger: true,
    });
    if (ok)
      remove.mutate(d.id, {
        onSuccess: () => {
          toast(`已删除「${l.title}」`);
          navigate("/admin/skills");
        },
        onError: (e) => toast(e.message, "error"),
      });
  }
  const busy = rewrite.isPending
    ? "正在重新生成介绍…"
    : update.isPending
      ? "正在从来源更新…"
      : remove.isPending
        ? "正在删除…"
        : null;

  return (
    <>
      <PaneHeader
        title={
          <span className="flex min-w-0 items-center gap-1.5">
            <a
              href="/admin/skills"
              onClick={linkClick("/admin/skills")}
              className="font-normal text-muted hover:text-fg"
            >
              技能
            </a>
            <span className="font-normal text-faint">/</span>
            <span className="truncate">{l?.title ?? name}</span>
          </span>
        }
        actions={
          d && (
            <div className="flex items-center gap-2">
              <label className="flex items-center gap-2 pr-1 text-[13px] text-muted">
                启用
                <Switch
                  label="启用技能"
                  checked={d.enabled}
                  disabled={toggle.isPending || !!busy}
                  onChange={(v) =>
                    toggle.mutate(
                      { skill: d, enabled: v },
                      {
                        onSuccess: () => toast(v ? "已启用" : "已停用"),
                        onError: (e) => toast(e.message, "error"),
                      },
                    )
                  }
                />
              </label>
              <Menu
                align="end"
                trigger={
                  <IconButton label="更多" className="h-8 w-8">
                    <More className="h-4 w-4" />
                  </IconButton>
                }
              >
                <MenuItem
                  icon={<Pencil className="h-4 w-4" />}
                  disabled={!!busy}
                  onSelect={() => {
                    setEditKey((n) => n + 1);
                    setEditing(true);
                  }}
                >
                  编辑介绍
                </MenuItem>
                <MenuItem
                  icon={<Sparkles className="h-4 w-4" />}
                  disabled={!!busy}
                  onSelect={() =>
                    rewrite.mutate(undefined, {
                      onSuccess: () => toast("已重新生成介绍"),
                      onError: (e) => toast(e.message, "error"),
                    })
                  }
                >
                  重新生成介绍
                </MenuItem>
                {d.source === "github" && (
                  <MenuItem
                    icon={<Refresh className="h-4 w-4" />}
                    disabled={!!busy}
                    onSelect={() =>
                      update.mutate(d.id, {
                        onSuccess: () => toast("已从来源更新"),
                        onError: (e) => toast(e.message, "error"),
                      })
                    }
                  >
                    从来源更新
                  </MenuItem>
                )}
                {link && (
                  <MenuItem
                    icon={<External className="h-4 w-4" />}
                    onSelect={() => window.open(link, "_blank", "noopener")}
                  >
                    查看来源
                  </MenuItem>
                )}
                <MenuItem
                  danger
                  icon={<Trash className="h-4 w-4" />}
                  disabled={!!busy}
                  onSelect={() => setTimeout(del)}
                >
                  删除
                </MenuItem>
              </Menu>
            </div>
          )
        }
      />
      <div className="page-scroll min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-6xl px-5 py-7 md:px-8">
          {error && !d ? (
            <Card>
              <Failed error={error} onRetry={() => void refetch()} />
            </Card>
          ) : !d || !l ? (
            <Loading />
          ) : (
            <>
              {busy && (
                <output className="mb-4 flex items-center gap-2 rounded-xl bg-accent-soft px-4 py-2.5 text-[13px] text-accent">
                  <Spinner className="h-4 w-4" />
                  {busy}
                </output>
              )}
              <div className="mb-6 flex items-start gap-4">
                <SkillIcon icon={l.icon} category={l.category} size="lg" />
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <h1 className="text-[20px] font-semibold">{l.title}</h1>
                    <span className="text-[13px] text-faint">{categoryLabel(l.category)}</span>
                    {!d.enabled && <Badge tone="warn">已停用</Badge>}
                  </div>
                  <p className="mt-1 text-[14px] text-muted">
                    {l.pending ? "正在生成中文介绍…" : l.summary}
                  </p>
                </div>
              </div>
              <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_320px]">
                <div className="min-w-0 space-y-5">
                  <Card className="px-5 py-4">
                    <Heading>能做什么</Heading>
                    <p className="text-[14px] leading-relaxed text-muted">
                      {l.details || l.summary || "（没有说明）"}
                    </p>
                    {l.examples.length > 0 && (
                      <>
                        <Heading className="mt-5">员工可以这样说</Heading>
                        <div className="flex flex-wrap gap-2">
                          {l.examples.map((e) => (
                            <span
                              key={e}
                              className="rounded-full bg-sunken px-3 py-1 text-[13px] text-muted"
                            >
                              {e}
                            </span>
                          ))}
                        </div>
                      </>
                    )}
                  </Card>
                  <Usage d={d} />
                </div>
                <div className="space-y-5">
                  <Agents d={d} />
                  <Tech d={d} link={link ?? null} onRaw={() => setRaw(true)} />
                </div>
              </div>
              <EditProfile key={editKey} d={d} open={editing} onClose={() => setEditing(false)} />
              <SkillFiles d={d} open={raw} onClose={() => setRaw(false)} />
            </>
          )}
        </div>
      </div>
    </>
  );
}

function Heading({
  children,
  className,
  aside,
}: {
  children: ReactNode;
  className?: string;
  aside?: ReactNode;
}) {
  return (
    <div className={cx("mb-2 flex items-baseline gap-2", className)}>
      <h2 className="text-[13.5px] font-medium">{children}</h2>
      {aside && <span className="ml-auto text-xs text-faint">{aside}</span>}
    </div>
  );
}

function Usage({ d }: { d: SkillDetail }) {
  return (
    <Card className="px-5 py-4">
      <Heading aside={`近 30 天 ${fmtNum(d.uses)} 次`}>最近使用</Heading>
      {d.recent.length === 0 ? (
        <p className="py-6 text-center text-[13px] text-faint">还没有智能体用过这个技能</p>
      ) : (
        <ul className="-mx-2 divide-y divide-line">
          {d.recent.map((u) => (
            <li
              key={u.runId}
              className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 px-2 py-2.5 text-[13px]"
            >
              <span className="min-w-0 basis-full truncate sm:flex-1 sm:basis-auto">
                {u.title || "未命名会话"}
              </span>
              <span className="min-w-0 truncate text-muted">
                {[u.user, u.agent].filter(Boolean).join(" · ") || "—"}
              </span>
              <span className="ml-auto shrink-0 text-right text-xs text-faint sm:w-24">
                {fmtTime(u.at)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function Agents({ d }: { d: SkillDetail }) {
  const save = useSetSkillAgents(d.name);
  const stored = () => d.agentList.filter((a) => a.on).map((a) => a.id);
  const [on, setOn] = useState(stored);
  const changed = d.agentList.some((a) => a.on !== on.includes(a.id));
  useLeaveGuard(changed);
  // 已保存的列表变了时，没有未保存的勾选才同步，否则保留当前勾选。
  const [base, setBase] = useState(d.agentList);
  if (base !== d.agentList) {
    setBase(d.agentList);
    if (!base.some((a) => a.on !== on.includes(a.id))) setOn(stored());
  }
  // 若取消勾选原本拥有“全部技能”的智能体，保存后它将转为显式绑定其余技能的列表。
  const narrows = d.agentList.some((a) => a.all && a.on && !on.includes(a.id));

  return (
    <Card className="px-5 py-4">
      <Heading>谁能用</Heading>
      {d.agentList.length === 0 ? (
        <p className="text-[13px] leading-relaxed text-muted">
          还没有打开「电脑」的智能体。在「智能体」里编辑，打开「电脑」后才能使用技能。
        </p>
      ) : (
        <>
          <ul className="-mx-2">
            {d.agentList.map((a) => (
              <li key={a.id}>
                <label className="flex cursor-pointer items-center gap-2.5 rounded-lg px-2 py-1.5 hover:bg-sunken/60">
                  <Checkbox
                    checked={on.includes(a.id)}
                    onChange={(v) => setOn(v ? [...on, a.id] : on.filter((x) => x !== a.id))}
                  />
                  <span className="min-w-0 flex-1 truncate text-[13.5px]">{a.name}</span>
                  {a.all && <span className="text-[11.5px] text-faint">全部技能</span>}
                </label>
              </li>
            ))}
          </ul>
          {!d.enabled && <p className="mt-2 text-xs text-warn">技能停用时，勾选的智能体也不能用</p>}
          {changed && (
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <span className="min-w-0 flex-1 text-xs text-faint">
                {narrows
                  ? "取消勾选「全部技能」的智能体后，它改为只用其余的技能"
                  : "有未保存的修改"}
              </span>
              <Button size="sm" variant="ghost" onClick={() => setOn(stored())}>
                放弃
              </Button>
              <Button
                variant="primary"
                size="sm"
                loading={save.isPending}
                onClick={() =>
                  save.mutate(on, {
                    onSuccess: () => toast("已保存"),
                    onError: (e) => toast(e.message, "error"),
                  })
                }
              >
                保存
              </Button>
            </div>
          )}
        </>
      )}
    </Card>
  );
}

function Tech({ d, link, onRaw }: { d: SkillDetail; link: string | null; onRaw: () => void }) {
  const repo =
    d.source === "upload"
      ? d.sourceUrl
      : d.sourceUrl
          .replace(/^https:\/\/(www\.)?/, "")
          .split("/")
          .slice(0, 3)
          .join("/");
  const rows: { label: string; value: ReactNode }[] = [
    { label: "名称", value: <span className="font-mono">{d.name}</span> },
    {
      label: "来源",
      value: link ? (
        <a
          href={link}
          target="_blank"
          rel="noreferrer"
          className="break-all hover:text-accent hover:underline"
        >
          {repo}
        </a>
      ) : (
        <span className="break-all">{d.source === "upload" ? `上传 · ${d.sourceUrl}` : repo}</span>
      ),
    },
    { label: "许可证", value: d.license ? <LicenseBadge license={d.license} /> : "—" },
    {
      label: "版本",
      value:
        [d.ref && d.ref.slice(0, 7), d.updatedAt && fmtTime(d.updatedAt)]
          .filter(Boolean)
          .join(" · ") || "—",
    },
    { label: "文件", value: `${d.fileList.length} 个 · ${size(d.size)}` },
  ];
  return (
    <Card className="px-5 py-4">
      <Heading>技术信息</Heading>
      <dl className="space-y-1.5 text-[13px]">
        {rows.map(({ label, value }) => (
          <div key={label} className="flex gap-3">
            <dt className="w-12 shrink-0 text-faint">{label}</dt>
            <dd className="min-w-0 flex-1">{value}</dd>
          </div>
        ))}
      </dl>
      <button
        type="button"
        onClick={onRaw}
        className="mt-3 text-[13px] text-accent hover:underline"
      >
        查看原始说明和文件
      </button>
    </Card>
  );
}

const ICON_NAMES: Record<string, string> = {
  doc: "文档",
  slides: "演示",
  sheet: "表格",
  pdf: "PDF",
  chart: "图表",
  image: "图片",
  palette: "配色",
  pen: "写作",
  search: "搜索",
  code: "代码",
  mail: "邮件",
  calendar: "日程",
  translate: "翻译",
  sparkles: "其他",
};

function EditProfile({ d, open, onClose }: { d: SkillDetail; open: boolean; onClose: () => void }) {
  const save = useSetSkillProfile(d.name);
  const [p, setP] = useState<SkillProfile>(() => look(d));
  const [examples, setExamples] = useState(() => look(d).examples.join("\n"));

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      width="w-[min(560px,calc(100vw-32px))]"
      title="编辑介绍"
      description="管理员和员工看到的样子，不影响智能体怎么用这个技能"
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button
            variant="primary"
            loading={save.isPending}
            disabled={!p.title.trim()}
            onClick={() =>
              save.mutate(
                {
                  ...p,
                  examples: examples
                    .split("\n")
                    .map((x) => x.trim())
                    .filter(Boolean),
                },
                {
                  onSuccess: () => {
                    toast("已保存");
                    onClose();
                  },
                  onError: (e) => toast(e.message, "error"),
                },
              )
            }
          >
            保存
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <div className="grid gap-4 sm:grid-cols-[1fr_160px]">
          <Field label="名称">
            <Input
              value={p.title}
              onChange={(e) => setP({ ...p, title: e.target.value })}
              maxLength={20}
            />
          </Field>
          <Field label="分类">
            <Select
              value={p.category}
              onChange={(v) => setP({ ...p, category: v })}
              options={CATEGORIES}
              className="w-full"
            />
          </Field>
        </div>
        <Field label="图标">
          <div className="flex flex-wrap gap-1.5">
            {Object.keys(ICONS).map((k) => (
              <Tooltip key={k} content={ICON_NAMES[k] ?? k}>
                <button
                  type="button"
                  aria-label={ICON_NAMES[k] ?? k}
                  aria-pressed={p.icon === k}
                  onClick={() => setP({ ...p, icon: k })}
                  className={cx(
                    "rounded-[12px] p-0.5 ring-2 transition",
                    p.icon === k ? "ring-accent" : "ring-transparent hover:ring-line-strong",
                  )}
                >
                  <SkillIcon icon={k} category={p.category} size="sm" />
                </button>
              </Tooltip>
            ))}
          </div>
        </Field>
        <Field label="一句话用途" hint="列表里显示">
          <Input
            value={p.summary}
            onChange={(e) => setP({ ...p, summary: e.target.value })}
            maxLength={60}
          />
        </Field>
        <Field label="能做什么" hint="详情页显示，写能做哪些事、适合什么场景">
          <Textarea
            rows={3}
            value={p.details}
            onChange={(e) => setP({ ...p, details: e.target.value })}
            maxLength={400}
          />
        </Field>
        <Field label="员工可以这样说" hint="每行一句，最多 5 句，每句 40 字以内">
          <Textarea rows={3} value={examples} onChange={(e) => setExamples(e.target.value)} />
        </Field>
      </div>
    </Dialog>
  );
}
