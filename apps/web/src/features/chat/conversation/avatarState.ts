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

/** By the tool's own name, then the kind its description gives, then a verb in a connector tool's name. */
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

/** How a reply ended: done, or an error. A stopped reply (the only "info" notice) gets nothing. */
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
    // Only the change from live to ended matters; the block's other fields are read at that moment.
  }, [b.live]);
  if (b.live) return { state: liveState(b), animate: true };
  if (ended) return { state: ended, animate: true };
  return { state: "idle", animate: false };
}
