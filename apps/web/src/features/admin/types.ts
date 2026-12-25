import type { ConversationKind } from "@/features/chat";
import type { Persona } from "@/features/persona";

export interface Agent {
  id: string;
  name: string;
  description: string;
  systemPrompt: string;
  /** 勾选的工具名，包括临时关闭的。 */
  tools: string[];
  computerEnabled: boolean;
  webSearch: boolean;
  visuals: boolean;
  /** null 表示使用默认模型。 */
  modelId: string | null;
  /** 智能体在电脑中可使用的技能列表；null 表示可使用全部已启用技能。 */
  skills: string[] | null;
  /** 电脑的规格和网络；null 表示沿用全局默认设置。 */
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

/** 对应服务端 `tools.Definition`。 */
export interface ToolDefinition {
  name: string;
  label: string;
  description: string;
  /** 以谁的身份执行；空表示和身份无关。 */
  identity: string;
  /** 执行前请发起人确认。 */
  confirm: boolean;
  /** 新建智能体时默认勾上。 */
  default: boolean;
}

/** 飞书工具，带上管理员的设置。 */
export interface FeishuTool extends ToolDefinition {
  scopes: { scope: string; label: string }[];
  enabled: boolean;
  /** 接在工具说明后面给模型看的补充说明。 */
  note: string;
}

interface ConnectorToolGroup {
  id: string;
  name: string;
  template: string | null;
  iconUrl: string | null;
  auth: "none" | "shared" | "user_oauth" | "identity";
  enabled: boolean;
  status: "unknown" | "ok" | "error";
  tools: {
    name: string;
    label: string;
    description: string;
    confirm: boolean;
  }[];
}

export interface ToolCatalog {
  general: ToolDefinition[];
  /** 包括关掉的；没有接入飞书时为 null。 */
  feishu: FeishuTool[] | null;
  /** 飞书接入没有停用。 */
  feishuEnabled: boolean;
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
  byEntry: { entry: ConversationKind; runs: number }[];
  byConnector: { id: string; name: string; calls: number; errors: number; people: number }[];
}

export interface AuditRow {
  id: string;
  at: string;
  /** 调用时的工具名称和参数摘要。 */
  label: string;
  summary: string;
  args: Record<string, unknown> | null;
  output: string | null;
  isError: boolean;
  durationMs: number | null;
  userName: string | null;
  agentName: string | null;
  /** 会话的入口；不属于任何 run 的记录为 null。 */
  entry: ConversationKind | null;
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
  /** 已关联飞书账号。 */
  feishu: boolean;
  /** 已关联单点登录账号。 */
  sso: boolean;
}
