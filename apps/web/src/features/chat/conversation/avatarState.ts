import { useEffect, useRef, useState } from "react";
import type { AvatarState } from "@/features/persona";
import type { Block } from "../blocks";

type ReplyBlock = Extract<Block, { kind: "reply" }>;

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

const BY_KIND: Record<string, AvatarState> = { search: "search", read: "read", send: "send", write: "compute" };

/** 依次按内置工具名、描述声明的 kind、连接器工具名中的动作词推断头像状态。 */
export function toolState(name: string, kind?: string): AvatarState {
  if (BY_TOOL[name]) return BY_TOOL[name];
  if (kind && BY_KIND[kind]) return BY_KIND[kind];
  const [, tool] = name.split("__");
  if (!tool) return "think";
  if (/send|post|notify|reply|message/i.test(tool)) return "send";
  if (/create|update|write|edit|delete|remove|add|set|upload/i.test(tool)) return "compute";
  return "search";
}

export function liveState(b: ReplyBlock): AvatarState {
  if (b.parts.some((p) => p.kind === "confirm" && p.status === "pending")) return "ask";
  const tool = b.tools.findLast((t) => !t.done);
  if (tool) return toolState(tool.name, tool.toolKind);
  return b.writing ? "write" : "think";
}

/** 回复结束时的头像状态：正常完成或出错；手动中止（唯一的 info 级别 notice）不展示结束态。 */
export function endState(b: ReplyBlock): AvatarState | null {
  const notice = b.parts.findLast((p) => p.kind === "notice");
  if (notice?.level === "error") return "error";
  if (notice?.level === "info") return null;
  return "happy";
}

export function useReplyAvatar(b: ReplyBlock): { state: AvatarState; animate: boolean } {
  const [ended, setEnded] = useState<AvatarState | null>(null);
  const wasLive = useRef(b.live);
  useEffect(() => {
    const finished = wasLive.current && !b.live;
    wasLive.current = b.live;
    if (b.live) setEnded(null);
    if (!finished) return;
    const s = endState(b);
    if (!s) return;
    setEnded(s);
    const timer = setTimeout(() => setEnded(null), s === "error" ? 2400 : 1600);
    return () => clearTimeout(timer);
    // 仅关心 live 从 true 变为 false 的瞬间，块内其余字段在触发时即时读取
  }, [b.live]);
  if (b.live) return { state: liveState(b), animate: true };
  if (ended) return { state: ended, animate: true };
  return { state: "idle", animate: false };
}
