import { AUTH_SHORT } from "../connectors/types";
import type { Agent, ToolCatalog } from "../types";

/** The tool that gives an agent its computer (a sandbox, with skills). */
export const COMPUTER = "computer";

/** One tool as the editor and the cards show it, whatever its source. */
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
  /** A connector: folded while none of its tools is on. */
  connector?: boolean;
  mark?: { template: string | null; iconUrl: string | null };
  tools: ToolRow[];
}

const FEISHU_TOOLS = new Set(["search_docs", "read_doc", "list_my_chats", "read_chat", "send_message", "create_scheduled_task", "list_scheduled_tasks", "manage_scheduled_task"]);

/** The tools an agent may get, by where they come from: general, Feishu, then each connector. */
export function groupsOf(catalog: ToolCatalog | undefined): ToolGroup[] {
  if (!catalog) return [];
  const row = (t: ToolCatalog["builtin"][number]): ToolRow => ({
    name: t.name,
    label: t.label,
    description: t.description,
    confirm: t.sideEffect,
    identity: t.identity !== "—" ? `以${t.identity}身份` : undefined,
  });
  return [
    { id: "general", title: "通用", tools: catalog.builtin.filter((t) => !FEISHU_TOOLS.has(t.name)).map(row) },
    { id: "feishu", title: "飞书", tools: catalog.builtin.filter((t) => FEISHU_TOOLS.has(t.name)).map(row) },
    ...catalog.connectors.map((g) => ({
      id: g.id,
      title: g.name,
      connector: true,
      mark: { template: g.template, iconUrl: g.iconUrl },
      note: [AUTH_SHORT[g.auth], !g.enabled ? "已停用" : g.status === "error" ? "连接异常" : ""].filter(Boolean).join(" · "),
      tools: g.tools.map((t) => ({ name: t.name, label: t.label, description: t.description, confirm: t.confirm })),
    })),
  ].filter((g) => g.tools.length > 0);
}

/** One line on an agent's card: what it can do, by group (飞书 8 项 · 电脑 · GitHub 3 项). */
export function abilitySummary(a: Pick<Agent, "tools">, groups: ToolGroup[]): string {
  const parts: string[] = [];
  for (const g of groups) {
    const on = g.tools.filter((t) => t.name !== COMPUTER && a.tools.includes(t.name)).length;
    if (on > 0) parts.push(`${g.title} ${on} 项`);
    if (g.id === "general" && a.tools.includes(COMPUTER)) parts.push("电脑");
  }
  return parts.join(" · ");
}
