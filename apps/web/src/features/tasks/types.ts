export interface ScheduledTask {
  id: string;
  name: string;
  prompt: string;
  cron: string;
  schedule: string;
  target: { type: "feishu_user" | "feishu_chat"; label: string };
  enabled: boolean;
  nextRunAt: string | null;
  lastRunAt: string | null;
  lastStatus: "succeeded" | "failed" | null;
  conversationId: string | null;
  createdAt: string;
  ownerName?: string;
}
