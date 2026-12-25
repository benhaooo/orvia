import type { ConversationKind, ConversationSummary } from "./types";

export function convTitle(c: ConversationSummary): string {
  if (c.kind === "feishu_p2p") return "与机器人的单聊";
  if (c.kind === "scheduled") return c.title ?? "定时任务";
  return c.title || (c.kind === "feishu_group" ? "飞书群聊" : "新对话");
}

/** 会话入口的名称，管理后台的统计也用它。 */
export const KIND_LABEL: Record<ConversationKind, string> = {
  web: "网页",
  feishu_p2p: "飞书私聊",
  feishu_group: "飞书群聊",
  scheduled: "定时任务",
};
