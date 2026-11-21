export interface Agent {
  id: string;
  name: string;
  description: string;
  systemPrompt: string;
  tools: string[];
  model: { provider: string; model: string; baseUrl?: string } | null;
  createdAt: string;
  updatedAt: string;
}

export interface ToolInfo {
  name: string;
  label: string;
  description: string;
  identity: string;
  sideEffect: boolean;
}

/** A connector's tools the admin enabled, for the agent editor. */
export interface ConnectorToolGroup {
  id: string;
  slug: string;
  name: string;
  template: string | null;
  iconUrl: string | null;
  auth: "none" | "shared" | "user_oauth" | "identity";
  enabled: boolean;
  status: "unknown" | "ok" | "error";
  tools: { name: string; label: string; description: string; confirm: boolean; readOnly: boolean }[];
}

export interface ToolCatalog {
  builtin: ToolInfo[];
  connectors: ConnectorToolGroup[];
}

export interface Overview {
  days: number;
  totals: { runs: number; succeeded: number; users: number; tokens: number; cost: number; toolCalls: number; toolErrors: number };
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
  authorized: boolean;
}
