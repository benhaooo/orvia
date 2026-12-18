import type { Item, Timeline } from "./timeline";

export type UserItem = Extract<Item, { kind: "user" }>;
export type ToolItem = Extract<Item, { kind: "tool" }>;
export type ConfirmItem = Extract<Item, { kind: "confirm" }>;
/** 处理过程中的一步：工具调用，或模型在两次工具调用之间说的话。 */
export type StepItem = Extract<Item, { kind: "tool" | "assistant" }>;
type ReplyPart = Extract<Item, { kind: "assistant" | "confirm" | "notice" | "files" }>;

export type Block =
  | { kind: "user"; key: string; item: UserItem; waiting?: boolean }
  | {
      kind: "reply";
      key: string;
      runId: string | null;
      steps: StepItem[];
      /** 最后一次工具调用之后的文字是正式回答；确认卡片、文件和提示无论出现在何时都放在这里。 */
      parts: ReplyPart[];
      live: boolean;
      writing?: boolean;
      startedAt?: string;
      endedAt?: string;
    };

function isWaiting(t: Timeline, it: Item) {
  if (it.kind !== "user" || !it.runId || !t.open.includes(it.runId) || t.runs[it.runId]?.start)
    return false;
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
      reply = { kind: "reply", key: `r-${it.key}`, runId: null, steps: [], parts: [], live: false };
      blocks.push(reply);
    }
    if (it.kind === "tool") {
      // 工具调用之前说的话都是过程，移入步骤
      reply.steps.push(...reply.parts.filter((p) => p.kind === "assistant"), it);
      reply.parts = reply.parts.filter((p) => p.kind !== "assistant");
    } else reply.parts.push(it);
    reply.writing = it.kind === "assistant";
    reply.runId ??= "runId" in it ? it.runId : null;
  }
  // 若回复块自身没有 runId（例如仅包含 notice），则归属于其前一条消息的 run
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
  // 一轮回复可能因插入了被合并的消息而被拆成多段
  const lastOfRun = new Map<string, Block>();
  for (const b of blocks) if (b.kind === "reply" && b.runId) lastOfRun.set(b.runId, b);
  // 仅最后一段代表仍在进行中的部分，并承载整轮回复的起止时间
  for (const b of blocks)
    if (b.kind === "reply" && b.runId && lastOfRun.get(b.runId) !== b)
      Object.assign(b, { live: false, writing: false, startedAt: undefined, endedAt: undefined });
  // run 已开启但尚未产生任何内容时，仍需补一个空的实时回复块以展示「思考中」
  const last = blocks.at(-1);
  if (last?.kind === "user" && last.item.runId && t.open.includes(last.item.runId)) {
    blocks.push({
      kind: "reply",
      key: `r-${last.key}`,
      runId: last.item.runId,
      steps: [],
      parts: [],
      live: true,
      startedAt: t.runs[last.item.runId]?.start,
    });
  }
  for (const it of waiting) blocks.push({ kind: "user", key: it.key, item: it, waiting: true });
  return blocks;
}

export const replyText = (b: Extract<Block, { kind: "reply" }>) =>
  b.parts
    .filter((p) => p.kind === "assistant")
    .map((p) => (p as { text: string }).text)
    .join("\n\n");
