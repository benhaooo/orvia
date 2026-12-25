import { AUTH_SHORT } from "../connectors/types";
import type { Agent, ToolCatalog } from "../types";

/** 智能体的能力：勾选的工具，和三项不是工具的能力。 */
export type Abilities = Pick<Agent, "tools" | "computerEnabled" | "webSearch" | "visuals">;

export interface ToolRow {
  /** 工具名；「联网搜索」和「可视化表达」是智能体自己的字段名。 */
  name: string;
  label: string;
  description: string;
  confirm: boolean;
  identity?: string;
}

export interface ToolGroup {
  id: string;
  title: string;
  note?: string;
  /** 接入的系统才有图标；通用工具没有。 */
  mark?: { template: string | null; iconUrl: string | null };
  tools: ToolRow[];
}

const FIELD_ROWS: (ToolRow & { name: "webSearch" | "visuals" })[] = [
  {
    name: "webSearch",
    label: "联网搜索",
    description: "用模型服务自带的搜索查公开信息，回答附出处",
    confirm: false,
  },
  {
    name: "visuals",
    label: "可视化表达",
    description:
      "在网页对话的回复里用流程图、步骤、图表、关键数字等帮助理解，需要时加上能操作的控件",
    confirm: false,
  },
];

const fieldOf = (name: string) => FIELD_ROWS.find((r) => r.name === name)?.name;

export function isOn(a: Abilities, name: string): boolean {
  const field = fieldOf(name);
  return field ? a[field] : a.tools.includes(name);
}

/** 打开或关闭几项能力，其余的不变。 */
export function turn<T extends Abilities>(a: T, names: string[], on: boolean): T {
  const next = { ...a };
  for (const name of names) {
    const field = fieldOf(name);
    if (field) next[field] = on;
  }
  const tools = names.filter((n) => !fieldOf(n));
  next.tools = on
    ? [...new Set([...a.tools, ...tools])]
    : a.tools.filter((t) => !tools.includes(t));
  return next;
}

/** 打开了几项能力。临时关闭的工具仍然勾选着，但现在用不了，不算在内。 */
export const countOn = (a: Abilities, groups: ToolGroup[]) =>
  groups.flatMap((g) => g.tools).filter((t) => isOn(a, t.name)).length +
  (a.computerEnabled ? 1 : 0);

/** 新建智能体时默认勾上的工具。没有接入飞书时没有飞书工具。 */
export const defaultTools = (catalog: ToolCatalog) =>
  [...catalog.general, ...(catalog.feishu ?? []).filter((t) => t.enabled)]
    .filter((t) => t.default)
    .map((t) => t.name);

const row = ({ name, label, description, confirm }: ToolRow): ToolRow => ({
  name,
  label,
  description,
  confirm,
});

export function groupsOf(catalog: ToolCatalog | undefined): ToolGroup[] {
  if (!catalog) return [];
  return [
    {
      id: "general",
      title: "通用",
      tools: [
        ...catalog.general.map((t) => ({
          ...row(t),
          identity: t.identity && `以${t.identity}身份`,
        })),
        ...FIELD_ROWS,
      ],
    },
    {
      id: "feishu",
      title: "飞书",
      mark: { template: "feishu", iconUrl: null },
      note: catalog.feishuEnabled ? "员工本人" : "员工本人 · 已停用",
      tools: (catalog.feishu ?? []).filter((t) => t.enabled).map(row),
    },
    ...catalog.connectors.map((g) => ({
      id: g.id,
      title: g.name,
      mark: { template: g.template, iconUrl: g.iconUrl },
      note: [AUTH_SHORT[g.auth], !g.enabled ? "已停用" : g.status === "error" ? "连接异常" : ""]
        .filter(Boolean)
        .join(" · "),
      tools: g.tools.map(row),
    })),
  ].filter((g) => g.tools.length > 0);
}

export function abilitySummary(a: Abilities, groups: ToolGroup[]): string {
  const parts: string[] = [];
  for (const g of groups) {
    const on = g.tools.filter((t) => isOn(a, t.name)).length;
    if (on > 0) parts.push(`${g.title} ${on} 项`);
    if (g.id === "general" && a.computerEnabled) parts.push("电脑");
  }
  return parts.join(" · ");
}
