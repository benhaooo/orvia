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
  connector?: boolean;
  mark?: { template: string | null; iconUrl: string | null };
  tools: ToolRow[];
}

const row = (t: ToolCatalog["builtin"][number]): ToolRow => ({
  name: t.name,
  label: t.label,
  description: t.description,
  confirm: t.sideEffect,
  identity: t.identity !== "—" ? `以${t.identity}身份` : undefined,
});

export function groupsOf(catalog: ToolCatalog | undefined): ToolGroup[] {
  if (!catalog) return [];
  return [
    { id: "general", title: "通用", tools: catalog.builtin.map(row) },
    // 统一汇总 MCP 连接器与平台内置工具包（如飞书）。
    ...catalog.connectors.map((g) => ({
      id: g.id,
      title: g.name,
      connector: true,
      mark: { template: g.template, iconUrl: g.iconUrl },
      note: [AUTH_SHORT[g.auth], !g.enabled ? "已停用" : g.status === "error" ? "连接异常" : ""]
        .filter(Boolean)
        .join(" · "),
      tools: g.tools.map((t) => ({
        name: t.name,
        label: t.label,
        description: t.description,
        confirm: t.confirm,
      })),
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
