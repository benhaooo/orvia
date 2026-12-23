import { useEffect, useState } from "react";

import type { AvatarState } from "@/features/persona";

import type { ReplyBlock } from "../blocks";

const BY_TOOL: Record<string, AvatarState> = {
  search_docs: "search",
  list_my_chats: "search",
  read_doc: "read",
  read_chat: "read",
  view: "read",
  bash: "compute",
  create_file: "compute",
  str_replace: "compute",
  send_message: "send",
  present_files: "send",
  save_to_feishu: "send",
  create_scheduled_task: "sched",
  list_scheduled_tasks: "sched",
  manage_scheduled_task: "sched",
};

const BY_KIND: Record<string, AvatarState> = {
  search: "search",
  read: "read",
  send: "send",
  write: "compute",
};

/** 依次按内置工具名、描述声明的 kind、连接器工具名中的动作词推断头像状态。 */
function toolState(name: string, kind?: string): AvatarState {
  if (BY_TOOL[name]) return BY_TOOL[name];
  if (kind && BY_KIND[kind]) return BY_KIND[kind];
  const [, tool] = name.split("__");
  if (!tool) return "think";
  if (/send|post|notify|reply|message/i.test(tool)) return "send";
  if (/create|update|write|edit|delete|remove|add|set|upload/i.test(tool)) return "compute";
  return "search";
}

function liveState(b: ReplyBlock): AvatarState {
  if (b.parts.some((p) => p.kind === "confirm" && p.status === "pending")) return "ask";
  const tool = b.steps.findLast((t) => t.kind === "tool" && !t.done);
  if (tool?.kind === "tool") return toolState(tool.name, tool.toolKind);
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
