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
  kind: "web" | "feishu_p2p" | "feishu_group" | "scheduled";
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

export interface Skill {
  id: string;
  name: string;
  description: string;
  license: string;
  /** 来源：github | upload */
  source: string;
  sourceUrl: string;
  path: string;
  ref: string;
  size: number;
  files: number;
  enabled: boolean;
  updatedAt?: string;
  /** 面向用户展示的技能简介；服务端尚未生成完成时为 null。 */
  profile: SkillProfile | null;
  agents: number;
  uses: number;
}

export interface SkillProfile {
  title: string;
  summary: string;
  details: string;
  /** 分类：docs | data | design | writing | research | dev | other */
  category: string;
  icon: string;
  examples: string[];
}

export interface SkillDetail extends Skill {
  readme: string;
  fileList: { path: string; size: number }[];
  /** 开启了电脑能力的智能体列表；`all` 为 true 表示可使用所有已启用技能。 */
  agentList: { id: string; name: string; on: boolean; all: boolean }[];
  recent: {
    runId: string;
    conversationId: string;
    title: string;
    user: string;
    agent: string;
    at: string;
  }[];
}

export interface SkillFileContent {
  path: string;
  size: number;
  /** 二进制文件或体积过大时为空字符串。 */
  text: string;
  binary: boolean;
}

export interface FoundSkill {
  name: string;
  description: string;
  license: string;
  path: string;
  files: number;
  size: number;
  installed: boolean;
}

export interface RecommendedSkill {
  source: string;
  name: string;
  license: string;
  profile: SkillProfile;
  essential: boolean;
  installed: boolean;
}
