import type { ScheduledTask } from "./types";

export const targetText = (t: ScheduledTask["target"]) => (t.type === "feishu_chat" ? `群「${t.label}」` : `${t.label}（私聊）`);
