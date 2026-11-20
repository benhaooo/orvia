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

export interface Overview {
  days: number;
  totals: { runs: number; succeeded: number; users: number; tokens: number; cost: number; toolCalls: number; toolErrors: number };
  daily: { day: string; runs: number; users: number; tokens: number }[];
  byAgent: { name: string; runs: number; tokens: number }[];
  byUser: { name: string; runs: number; tokens: number }[];
  byTool: { tool: string; label: string; calls: number; errors: number }[];
  bySource: { source: string; runs: number }[];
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
