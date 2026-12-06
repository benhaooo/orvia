import type { Item, Timeline } from "./timeline";

export type UserItem = Extract<Item, { kind: "user" }>;
export type ToolItem = Extract<Item, { kind: "tool" }>;
export type ConfirmItem = Extract<Item, { kind: "confirm" }>;
export type ReplyPart = Extract<Item, { kind: "assistant" | "confirm" | "notice" | "files" }>;

/** What the message list renders: a person's message, or the agent's reply to it (its tool calls folded together). */
export type Block =
  | { kind: "user"; key: string; item: UserItem; waiting?: boolean }
  | {
      kind: "reply";
      key: string;
      runId: string | null;
      tools: ToolItem[];
      parts: ReplyPart[];
      live: boolean;
      /** Still going and the newest thing in it is text: the model is writing, not using a tool. */
      writing?: boolean;
      startedAt?: string;
      endedAt?: string;
    };

/** A message sent while another reply is going on, not yet picked up: shown last, as waiting. */
function isWaiting(t: Timeline, it: Item) {
  if (it.kind !== "user" || !it.runId || !t.open.includes(it.runId) || t.runs[it.runId]?.start) return false;
  return t.open.some((r) => r !== it.runId && t.runs[r]?.start && !t.runs[r]?.end);
}

export function toBlocks(t: Timeline): Block[] {
  const blocks: Block[] = [];
  const waiting = t.items.filter((it): it is UserItem => isWaiting(t, it));
  for (const it of t.items) {
    if (waiting.includes(it as UserItem)) continue;
    if (it.kind === "user") {
      blocks.push({ kind: "user", key: it.key, item: it });
      continue;
    }
    let reply = blocks.at(-1);
    if (reply?.kind !== "reply") {
      reply = { kind: "reply", key: `r-${it.key}`, runId: null, tools: [], parts: [], live: false };
      blocks.push(reply);
    }
    if (it.kind === "tool") reply.tools.push(it);
    else reply.parts.push(it);
    reply.writing = it.kind === "assistant";
    reply.runId ??= "runId" in it ? it.runId : null;
  }
  // A reply belongs to the run of the message before it, when it has none of its own (e.g. only a notice).
  for (let i = 0; i < blocks.length; i++) {
    const b = blocks[i];
    if (b.kind !== "reply") continue;
    const prev = blocks[i - 1];
    if (!b.runId && prev?.kind === "user") b.runId = prev.item.runId;
    if (b.runId) {
      b.live = t.open.includes(b.runId);
      b.startedAt = t.runs[b.runId]?.start;
      b.endedAt = t.runs[b.runId]?.end;
    }
  }
  for (const b of blocks) if (b.kind === "reply") b.writing = b.live && b.writing;
  // A reply split by a message taken into it.
  const lastOfRun = new Map<string, Block>();
  for (const b of blocks) if (b.kind === "reply" && b.runId) lastOfRun.set(b.runId, b);
  // Only its last part is still going, and that part carries the whole reply's time.
  for (const b of blocks)
    if (b.kind === "reply" && b.runId && lastOfRun.get(b.runId) !== b) Object.assign(b, { live: false, writing: false, startedAt: undefined, endedAt: undefined });
  // A message whose run has started but produced nothing yet still gets an (empty, live) reply, for "思考中".
  const last = blocks.at(-1);
  if (last?.kind === "user" && last.item.runId && t.open.includes(last.item.runId)) {
    blocks.push({ kind: "reply", key: `r-${last.key}`, runId: last.item.runId, tools: [], parts: [], live: true, startedAt: t.runs[last.item.runId]?.start });
  }
  for (const it of waiting) blocks.push({ kind: "user", key: it.key, item: it, waiting: true });
  return blocks;
}

/** The reply's text, for copying. */
export const replyText = (b: Extract<Block, { kind: "reply" }>) =>
  b.parts
    .filter((p) => p.kind === "assistant")
    .map((p) => (p as { text: string }).text)
    .join("\n\n");
