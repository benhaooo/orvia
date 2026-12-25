import type { FeishuTool } from "../types";

export type PlatformStatus =
  | "connected"
  | "attention"
  | "error"
  | "off"
  | "not_configured"
  | "unavailable";

export interface Bot {
  name: string;
  avatarUrl: string | null;
  openId: string;
}

interface FeishuStats {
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

interface Scope {
  scope: string;
  label: string;
}

/** 飞书工具，带上近 30 天的调用次数。 */
export interface FeishuToolUse extends FeishuTool {
  calls: number;
  errors: number;
}

export type Edition = "feishu" | "lark";

export interface FeishuDetail {
  configured: boolean;
  config: {
    appId: string;
    edition: Edition;
    agentId: string;
    enabled: boolean;
    updatedAt: string;
  } | null;
  bot: Bot | null;
  checks: Check[];
  stats: FeishuStats | null;
  setup: {
    redirectUrl: string;
    appScopes: Scope[];
    userScopes: Scope[];
    events: { kind: string; name: string; key: string }[];
  };
  agents: { id: string; name: string }[];
  /** 没有接入飞书时为空。 */
  toolGroups: { name: string; description: string; tools: FeishuToolUse[] }[];
  /** 给模型的飞书工具使用说明，和它的默认内容。 */
  instructions: string;
  defaultInstructions: string;
}
