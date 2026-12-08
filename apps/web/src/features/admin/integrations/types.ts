export type PlatformStatus = "connected" | "attention" | "error" | "off" | "not_configured" | "unavailable";

export interface Bot {
  name: string;
  avatarUrl: string | null;
  openId: string;
}

export interface FeishuStats {
  authorized: number;
  linked: number;
  runs7d: number;
  people7d: number;
  groups: number | null;
}

export interface PlatformSummary {
  id: string;
  name: string;
  description: string;
  available: boolean;
  status: PlatformStatus;
  bot: Bot | null;
  stats: FeishuStats | null;
}

export interface IntegrationList {
  platforms: PlatformSummary[];
  web: { url: string };
}

export interface Check {
  id: string;
  label: string;
  state: "ok" | "warn" | "error" | "off";
  detail: string;
}

export interface Scope {
  scope: string;
  label: string;
  required?: boolean;
}

export interface SkillTool {
  name: string;
  label: string;
  description: string;
  identity: string;
  sideEffect: boolean;
  userScopes: string[];
  /** The tool is on in the Feishu pack (connectors). */
  on: boolean;
  agents: { id: string; name: string; enabled: boolean }[];
  calls: number;
  errors: number;
}

export interface SkillGroup {
  id: string;
  name: string;
  description: string;
  tools: SkillTool[];
}

export type Edition = "feishu" | "lark";

export interface FeishuDetail {
  configured: boolean;
  config: { appId: string; hasSecret: boolean; edition: Edition; agentId: string; enabled: boolean; updatedAt: string } | null;
  bot: Bot | null;
  checks: Check[];
  stats: FeishuStats | null;
  skills: SkillGroup[];
  setup: { redirectUrl: string; appScopes: Scope[]; userScopes: Scope[]; events: { kind: string; name: string; key: string }[] };
  agents: { id: string; name: string }[];
  /** The Feishu tool pack's connector; id is null before Feishu is connected. */
  pack: { id: string | null; enabled: boolean };
}
