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
  /** The templates agents may pick; `template` is the default one. */
  specs: Spec[];
}

/** A sandbox template agents may use, under a name people understand. */
export interface Spec {
  template: string;
  name: string;
  description: string;
}

/** A template on the sandbox service. cpu is in millicores; 0 when the service does not say. */
export interface CubeTemplate {
  templateID: string;
  aliases: string[] | null;
  status: string;
  createdAt: string;
  cpu: number;
  memoryMB: number;
}

/** What the settings form sends; an empty apiKey keeps the stored one. */
export type SandboxInput = Omit<SandboxSettings, "hasKey" | "specs" | "template"> & { apiKey: string };

export interface LiveSandbox {
  conversationId: string;
  sandboxId: string;
  kind: "web" | "feishu_p2p" | "feishu_group" | "scheduled";
  title: string | null;
  user: string;
  /** running | paused | gone | unknown */
  state: string;
  createdAt: string;
  lastUsedAt: string;
  memoryMB: number;
  deleted: boolean;
  template: string;
  /** open | closed | allowlist:a.com,b.com */
  network: string;
}

export interface SandboxOverview {
  settings: SandboxSettings;
  sandboxes: LiveSandbox[];
  files: number;
  fileBytes: number;
  error?: string;
}

/** A skill installed from GitHub / skills.sh / a zip. */
export interface Skill {
  id: string;
  name: string;
  description: string;
  license: string;
  /** github | upload */
  source: string;
  sourceUrl: string;
  path: string;
  ref: string;
  size: number;
  files: number;
  enabled: boolean;
  updatedAt?: string;
  /** How people see it; null while the server is still writing it. */
  profile: SkillProfile | null;
  /** Agents that may use it. */
  agents: number;
  /** Runs that read it in the last 30 days. */
  uses: number;
}

/** A skill's Chinese name card. */
export interface SkillProfile {
  title: string;
  summary: string;
  details: string;
  /** docs | data | design | writing | research | dev | other */
  category: string;
  icon: string;
  examples: string[];
}

export interface SkillDetail extends Skill {
  readme: string;
  fileList: { path: string; size: number }[];
  /** Agents with the computer on; `all` = it may use every enabled skill. */
  agentList: { id: string; name: string; on: boolean; all: boolean }[];
  recent: { runId: string; conversationId: string; title: string; user: string; agent: string; at: string }[];
}

export interface SkillFileContent {
  path: string;
  size: number;
  /** Empty when binary or too large. */
  text: string;
  binary: boolean;
}

/** A skill found in a source before installing. */
export interface FoundSkill {
  name: string;
  description: string;
  license: string;
  path: string;
  files: number;
  size: number;
  installed: boolean;
}

/** A skill the console offers to install with one click. */
export interface RecommendedSkill {
  source: string;
  name: string;
  license: string;
  profile: SkillProfile;
  /** What most companies want first. */
  essential: boolean;
  installed: boolean;
}
