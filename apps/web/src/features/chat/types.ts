import type { Persona } from "@/features/persona";
import type { PreviewKind } from "@/features/preview";

export interface AgentSummary {
  id: string;
  name: string;
  description: string;
  persona: Persona;
}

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

// 对应后端 actions.Status 和 runs.SourceType。
export type ConfirmStatus = "pending" | "confirmed" | "cancelled" | "expired" | "done" | "failed";
export type SourceType = "web" | "feishu" | "scheduled";

// 字段与后端 events 包中各事件的 Data 结构体对应。
export type EventPayload =
  | {
      type: "user";
      data: {
        text: string;
        name: string;
        userId: string | null;
        via: SourceType;
        files?: { id: string; name: string; size: number }[];
      };
    }
  | { type: "text"; data: { delta: string; seq?: number } }
  | {
      type: "tool_start";
      data: {
        seq?: number;
        id: string;
        name: string;
        label: string;
        args: Record<string, unknown> | null;
        kind?: string;
        summary?: string;
      };
    }
  | {
      type: "tool_end";
      data: { id: string; name: string; ok: boolean; output: string; ms: number };
    }
  | {
      type: "confirm";
      data: {
        actionId: string;
        title: string;
        body: string;
        status: ConfirmStatus;
        detail?: string;
      };
    }
  | { type: "files"; data: { files: DeliveredFile[] } }
  | { type: "outputs"; data: { files: LiveOutput[] | null } }
  | { type: "run_start"; data: Record<string, never> }
  | { type: "title"; data: { title: string } }
  | { type: "run_merged"; data: { into: string } }
  | {
      type: "run_end";
      data: {
        aborted: boolean;
        error?: string;
        usage?: {
          input: number;
          output: number;
          cacheRead: number;
          cacheWrite: number;
          totalTokens: number;
          cost: number;
        };
      };
    };

// 对应后端 events.UIEvent。
export type UiEvent = EventPayload & { id: number; runId: string | null; at: string };

export type Item =
  | {
      kind: "user";
      key: string;
      runId: string | null;
      text: string;
      name: string;
      userId: string | null;
      via: SourceType;
      at: string;
      files?: { id: string; name: string; size: number }[];
    }
  | { kind: "assistant"; key: string; runId: string | null; text: string; persistedSeq?: number }
  | {
      kind: "tool";
      key: string;
      runId: string | null;
      id: string;
      name: string;
      label: string;
      args: Record<string, unknown> | null;
      done: boolean;
      ok?: boolean;
      output?: string;
      ms?: number;
      /** 来自服务端工具描述（tooldesc）的类型：search | read | send | write。 */
      toolKind?: string;
      /** 工具描述中指定的摘要参数值，用于活动栏展示。 */
      summary?: string;
    }
  | {
      kind: "confirm";
      key: string;
      actionId: string;
      title: string;
      body: string;
      status: ConfirmStatus;
      detail?: string;
    }
  | { kind: "notice"; key: string; level: "info" | "error"; text: string }
  | { kind: "files"; key: string; runId: string | null; files: DeliveredFile[] };

// 对应后端 conversations.TimelineSnapshot。
export interface TimelineSnapshot {
  items: Item[];
  open: string[];
  runs: Record<string, { start?: string; end?: string }>;
  liveOutputsByRun: Record<string, LiveOutput[]>;
  liveCursor: number;
  hasMore: boolean;
  nextBefore: string | null;
}
