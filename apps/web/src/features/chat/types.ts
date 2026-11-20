export interface AgentSummary {
  id: string;
  name: string;
  description: string;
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

export interface UiEvent {
  id: number;
  type: string;
  runId: string | null;
  data: any;
  at: string;
}
