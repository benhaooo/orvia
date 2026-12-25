import { useEffect, useState } from "react";

import type { AvatarState } from "@/features/persona";

import type { ReplyBlock } from "../blocks";
import type { ToolKind } from "../types";

const BY_KIND: Record<ToolKind, AvatarState> = {
  search: "search",
  read: "read",
  send: "send",
  write: "compute",
  run: "compute",
  schedule: "sched",
  deliver: "send",
};

function liveState(b: ReplyBlock): AvatarState {
  if (b.parts.some((p) => p.kind === "confirm" && p.status === "pending")) return "ask";
  const tool = b.steps.findLast((t) => t.kind === "tool" && !t.done);
  if (tool?.kind === "tool") return (tool.toolKind && BY_KIND[tool.toolKind]) ?? "think";
  return b.writing ? "write" : "think";
}

/** 回复结束时的头像状态：正常完成或出错；手动中止（唯一的 info 级别 notice）不展示结束态。 */
function endState(b: ReplyBlock): AvatarState | null {
  const notice = b.parts.findLast((p) => p.kind === "notice");
  if (notice?.level === "error") return "error";
  if (notice?.level === "info") return null;
  return "happy";
}

/** 最新一段回复对应的头像动作；没有回复或回复早已结束时静止不动。 */
export function useAvatarState(b: ReplyBlock | undefined): {
  state: AvatarState;
  animate: boolean;
} {
  const live = !!b?.live;
  // live 从 true 变为 false 的那一刻，短暂展示结束态。
  const [wasLive, setWasLive] = useState(live);
  const [ended, setEnded] = useState<AvatarState | null>(null);
  if (wasLive !== live) {
    setWasLive(live);
    setEnded(wasLive && b ? endState(b) : null);
  }
  useEffect(() => {
    if (!ended) return;
    const timer = setTimeout(() => setEnded(null), ended === "error" ? 2400 : 1600);
    return () => clearTimeout(timer);
  }, [ended]);
  if (b?.live) return { state: liveState(b), animate: true };
  if (ended) return { state: ended, animate: true };
  return { state: "idle", animate: false };
}
