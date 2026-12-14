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
  | { type: "text"; data: { delta: string } }
  | {
      type: "tool_start";
      data: {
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
