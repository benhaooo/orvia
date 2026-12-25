import type { LastRun, ScheduledTask } from "./types";

/** 接在「结果」后面读，和后端 Target.Describe 的说法一致。 */
export function resultText(t: Pick<ScheduledTask, "deliverTo" | "chatName">): string {
  if (t.deliverTo === "feishu_dm") return "发到飞书私聊";
  if (t.deliverTo === "feishu_group") return `发到飞书群「${t.chatName}」`;
  return "只留在网页";
}

export interface RunNote {
  tone: "accent" | "neutral" | "warn" | "bad";
  label: string;
  /** 具体原因。 */
  detail?: string;
}

/** 最近一次运行要提醒的情况；没运行过，或顺利完成时为 null。 */
export function runNote(run: LastRun | null): RunNote | null {
  if (run?.status === "running") return { tone: "accent", label: "正在执行" };
  if (run?.status === "failed") return { tone: "bad", label: "失败" };
  if (run?.status === "aborted") return { tone: "neutral", label: "已停止" };
  if (run?.deliveryError) return { tone: "warn", label: "没送达", detail: run.deliveryError };
  return null;
}
