import type { ConversationKind } from "@/features/chat";

export type Network = "open" | "allowlist" | "closed";

export interface SandboxSettings {
  enabled: boolean;
  apiUrl: string;
  hasKey: boolean;
  proxyUrl: string;
  domain: string;
  template: string;
  network: Network;
  allowDomains: string[];
  maxRunning: number;
  idleMinutes: number;
  keepDays: number;
  maxPaused: number;
  fileDays: number;
  specs: Spec[];
}

export interface Spec {
  template: string;
  name: string;
  description: string;
}

/** 沙箱服务端的模板信息；cpu 单位为 millicore，服务端未返回时为 0。 */
export interface CubeTemplate {
  templateID: string;
  aliases: string[] | null;
  status: string;
  createdAt: string;
  cpu: number;
  memoryMB: number;
}

/** 设置表单提交结构；apiKey 留空则保留已保存的密钥。 */
export type SandboxInput = Omit<SandboxSettings, "hasKey" | "specs" | "template"> & {
  apiKey: string;
};

export interface LiveSandbox {
  conversationId: string;
  sandboxId: string;
  kind: ConversationKind;
  title: string | null;
  user: string;
  /** 运行状态：running | paused | gone | unknown */
  state: string;
  createdAt: string;
  lastUsedAt: string;
  memoryMB: number;
  deleted: boolean;
  template: string;
  /** 网络模式：open | closed | allowlist:a.com,b.com */
  network: string;
}

export interface SandboxOverview {
  settings: SandboxSettings;
  sandboxes: LiveSandbox[];
  files: number;
  fileBytes: number;
  error?: string;
}
