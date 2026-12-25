import type { Persona } from "@/features/persona";
import type { PreviewKind } from "@/features/preview";

export interface AgentSummary {
  id: string;
  name: string;
  description: string;
  persona: Persona;
}

/** 会话的入口，对应后端 chat.Kind。 */
export type ConversationKind = "web" | "feishu_p2p" | "feishu_group" | "scheduled";

export interface ConversationSummary {
  id: string;
  kind: ConversationKind;
  title: string | null;
  agentId: string;
  agentName: string;
  updatedAt: string;
  running: boolean;
}

export interface DeliveredFile {
  id: string;
  name: string;
  mimeType: string;
  size: number;
  version: number;
  preview: PreviewKind;
}

export interface ConversationFile {
  path: string;
  name: string;
  source: "input" | "output";
  mimeType: string;
  preview: PreviewKind;
  versions: {
    id: string;
    version: number;
    size: number;
    delivered: boolean;
    runId: string | null;
    createdAt: string;
  }[];
}

export interface LiveOutput {
  path: string;
  name: string;
  size: number;
  modified: string;
}

// 对应后端 confirmations.Status、chat.Via 和 timeline.UserStatus。
export type ConfirmStatus = "pending" | "confirmed" | "cancelled" | "expired" | "done" | "failed";
/** authorization 是员工授权之后，系统替他说的「请继续」。 */
export type Via = "web" | "feishu" | "schedule" | "authorization";
export type UserStatus = "waiting" | "cancelled";

/** 对应后端 confirmations.Item。 */
export interface ConfirmAction {
  callId: string;
  title: string;
  /** Markdown。 */
  body: string;
  /** 执行之后才有。 */
  status?: "done" | "failed";
  detail?: string;
}

/** 工具的类别，对应后端 tooldesc.Kind。连接器可以声明这里没有的取值，按普通工具显示。 */
export type ToolKind = "search" | "read" | "send" | "write" | "run" | "schedule" | "deliver";

/**
 * 时间线上的一项，对应后端 timeline.Item。历史和推送里同一项的键相同。
 * 只有员工消息的 runId 可能为 null，表示没有 run 处理它。
 */
export type Item = { key: string; runId: string | null } & (
  | {
      kind: "user";
      status?: UserStatus;
      text: string;
      name: string;
      userId: string;
      via: Via;
      at: string;
      /** 飞书附件下载之前没有 fileId 和 size。 */
      files?: { fileId?: string; name: string; size?: number }[];
    }
  | { kind: "assistant"; text: string; done: boolean }
  | {
      kind: "tool";
      label: string;
      toolKind?: ToolKind;
      /** 这次调用的摘要，例如搜索词、文件名。 */
      summary?: string;
      done: boolean;
      /** 完成后才有。 */
      ok?: boolean;
      output?: string;
      ms?: number;
    }
  | {
      kind: "confirm";
      id: string;
      status: ConfirmStatus;
      /** 一起同意或拒绝的几项操作，至少一项。 */
      items: ConfirmAction[];
    }
  | { kind: "files"; files: DeliveredFile[] }
  | { kind: "notice"; level: "info" | "error"; text: string }
);

/** 对应后端 timeline.Run。没有 end 表示正在执行。 */
export interface Run {
  id: string;
  userId: string;
  start: string;
  end?: string;
}

/** 服务端推送的一次变化，对应后端 timeline.Push。 */
export type Push = { id: number } & (
  | { type: "put"; data: { item: Item; move?: boolean } }
  | { type: "text"; data: { key: string; runId: string; delta: string } }
  | { type: "run"; data: Run }
  | { type: "outputs"; data: { files: LiveOutput[] } }
  | { type: "title"; data: { title: string } }
);

// 对应后端 conversations.Snapshot。
export interface Snapshot {
  items: Item[];
  runs: Record<string, Run>;
  outputs: LiveOutput[];
  cursor: number;
  hasMore: boolean;
  nextBefore: string | null;
}
