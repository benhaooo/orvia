/** 对应后端 tasks.DeliverTo：结果总会留在网页，这里说的是另外发到哪。 */
export type DeliverTo = "web" | "feishu_dm" | "feishu_group";

/** 对应后端 chat.RunStatus。 */
export type RunStatus = "running" | "succeeded" | "failed" | "aborted";

export interface LastRun {
  status: RunStatus;
  at: string;
  /** 结果没能送到飞书的原因；null 表示没有出错。 */
  deliveryError: string | null;
}

export interface ScheduledTask {
  id: string;
  name: string;
  prompt: string;
  cron: string;
  schedule: string;
  deliverTo: DeliverTo;
  /** 只有 deliverTo 为 feishu_group 时才有。 */
  chatName: string | null;
  enabled: boolean;
  nextRunAt: string | null;
  /** null 表示还没运行过。 */
  lastRun: LastRun | null;
  conversationId: string;
  createdAt: string;
  ownerName: string;
}
