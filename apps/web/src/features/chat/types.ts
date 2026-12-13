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

export interface UiEvent {
  id: number;
  type: string;
  runId: string | null;
  data: any;
  at: string;
}
