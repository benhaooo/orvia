import { AUTH_SHORT } from "../connectors/types";
import type { Agent, ToolCatalog } from "../types";

export const COMPUTER = "computer";

export interface ToolRow {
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
      tools: catalog.general.map((t) => ({
        ...row(t),
        identity: t.identity && `以${t.identity}身份`,
      })),
    },
    {
      id: "feishu",
      title: "飞书",
      mark: { template: "feishu", iconUrl: null },
      note: "员工本人",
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

export function abilitySummary(a: Pick<Agent, "tools">, groups: ToolGroup[]): string {
  const parts: string[] = [];
  for (const g of groups) {
    const on = g.tools.filter((t) => t.name !== COMPUTER && a.tools.includes(t.name)).length;
    if (on > 0) parts.push(`${g.title} ${on} 项`);
    if (g.id === "general" && a.tools.includes(COMPUTER)) parts.push("电脑");
  }
  return parts.join(" · ");
}
