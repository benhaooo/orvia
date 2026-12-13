import type { Persona } from "@/features/persona";

export interface Agent {
  id: string;
  name: string;
  description: string;
  systemPrompt: string;
  tools: string[];
  /** null 表示使用默认模型。 */
  modelId: string | null;
  /** 智能体在电脑中可使用的技能列表；null 表示可使用全部已启用技能。 */
  skills: string[] | null;
  /** 智能体独立的沙箱规格与网络配置；null 表示沿用全局默认设置。 */
  computer: AgentComputer | null;
  maxTurns: number;
  persona: Persona;
  createdAt: string;
  updatedAt: string;
}

/** 智能体的电脑配置；缺省字段沿用沙箱设置页的全局默认值。 */
export interface AgentComputer {
  spec?: string;
  network?: "open" | "allowlist" | "closed";
  allowDomains?: string[];
}

export interface ToolInfo {
  name: string;
  label: string;
  description: string;
  identity: string;
  sideEffect: boolean;
}

export interface ConnectorToolGroup {
  id: string;
  /** `"mcp"` 或原生工具包（如 `"feishu"`）。 */
  kind: string;
  slug: string;
  name: string;
  template: string | null;
  iconUrl: string | null;
  auth: "none" | "shared" | "user_oauth" | "identity" | "platform";
  enabled: boolean;
  status: "unknown" | "ok" | "error";
  tools: {
    name: string;
    label: string;
    description: string;
    confirm: boolean;
    readOnly: boolean;
  }[];
}

export interface ToolCatalog {
  builtin: ToolInfo[];
  connectors: ConnectorToolGroup[];
}

export interface Overview {
  days: number;
  totals: {
    runs: number;
    succeeded: number;
    users: number;
    tokens: number;
    cost: number;
    toolCalls: number;
    toolErrors: number;
  };
  daily: { day: string; runs: number; users: number; tokens: number }[];
  byAgent: { name: string; runs: number; tokens: number }[];
  byUser: { name: string; runs: number; tokens: number }[];
  byTool: { tool: string; label: string; calls: number; errors: number }[];
  bySource: { source: string; runs: number }[];
  byConnector: { id: string; name: string; calls: number; errors: number; people: number }[];
}

export interface AuditRow {
  id: string;
  at: string;
  tool: string;
  toolLabel: string;
  args: unknown;
  output: string | null;
  isError: boolean;
  durationMs: number | null;
  userName: string | null;
  agentName: string | null;
  source: string | null;
}

export interface Member {
  id: string;
  name: string;
  avatarUrl: string | null;
  role: "admin" | "member";
  status: "active" | "disabled";
  createdAt: string;
  lastActiveAt: string | null;
  runs: number;
  /** 是否已完成本人身份的飞书工具授权。 */
  authorized: boolean;
  email: string | null;
  hasPassword: boolean;
  /** 已绑定的 SSO / IM 账号；OIDC 类型下 name 为对应登录按钮文案。 */
  signIns: { type: "feishu" | "oidc"; name: string | null }[];
}
