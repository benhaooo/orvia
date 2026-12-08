import type { Persona } from "@/features/persona";

export interface Agent {
  id: string;
  name: string;
  description: string;
  systemPrompt: string;
  tools: string[];
  model: ModelConfig | null;
  /** Skills the agent may use on its computer; null = every enabled skill. */
  skills: string[] | null;
  /** The agent's own sandbox spec and network; null = the defaults. */
  computer: AgentComputer | null;
  maxTurns: number;
  persona: Persona;
  createdAt: string;
  updatedAt: string;
}

/** An agent's computer: empty fields follow the defaults set on the sandbox page. */
export interface AgentComputer {
  spec?: string;
  network?: "open" | "allowlist" | "closed";
  allowDomains?: string[];
}

/** An agent's model; null means the deployment's default. The API key is always the deployment's. */
export interface ModelConfig {
  /** Wire protocol: openai | anthropic | google; empty = guess from the provider. */
  api?: string;
  provider: string;
  model: string;
  baseUrl?: string;
  vision?: boolean;
  /** Tokens the model takes in one request; empty = known for the model, else 128K. */
  contextWindow?: number;
  /** How long a conversation may grow before it is summarized; empty = 200K. */
  compactLimit?: number;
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
  /** "mcp", or a native tool pack ("feishu"). */
  kind: string;
  slug: string;
  name: string;
  template: string | null;
  iconUrl: string | null;
  auth: "none" | "shared" | "user_oauth" | "identity" | "platform";
  enabled: boolean;
  status: "unknown" | "ok" | "error";
  tools: { name: string; label: string; description: string; confirm: boolean; readOnly: boolean }[];
}

export interface ToolCatalog {
  builtin: ToolInfo[];
  connectors: ConnectorToolGroup[];
  defaultModel: ModelConfig;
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
  /** Has authorized Feishu tools as themself. */
  authorized: boolean;
  email: string | null;
  hasPassword: boolean;
  /** Linked SSO / IM accounts; name is the OIDC provider's button text. */
  signIns: { type: "feishu" | "oidc"; name: string | null }[];
}
