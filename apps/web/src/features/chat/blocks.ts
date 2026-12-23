import { countVisuals, splitReply } from "@/features/visuals";

import type { Item, Timeline } from "./timeline";

export type UserItem = Extract<Item, { kind: "user" }>;
export type ToolItem = Extract<Item, { kind: "tool" }>;
export type ConfirmItem = Extract<Item, { kind: "confirm" }>;
/** 处理过程中的一步：工具调用，或模型在两次工具调用之间说的话。 */
export type StepItem = Extract<Item, { kind: "tool" | "assistant" }>;
type AssistantItem = Extract<Item, { kind: "assistant" }>;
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
      /** 同一个 run 里，这一段之前已经有几个可视化内容。 */
      visualStart: number;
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
      reply = {
        kind: "reply",
        key: `r-${it.key}`,
        runId: null,
        steps: [],
        parts: [],
        visualStart: 0,
        live: false,
      };
      blocks.push(reply);
    }
    if (it.kind === "tool") {
      // 工具调用之前说的话都是过程，移入步骤；带图形的留在外面，那是给员工看的内容
      const notes = reply.parts.filter((p) => p.kind === "assistant" && countVisuals(p.text) === 0);
      reply.steps.push(...(notes as AssistantItem[]), it);
      reply.parts = reply.parts.filter((p) => !notes.includes(p));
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
  const uis = new Map<string, number>();
  for (const b of blocks) {
    if (b.kind !== "reply" || !b.runId) continue;
    b.visualStart = uis.get(b.runId) ?? 0;
    uis.set(b.runId, b.visualStart + b.parts.reduce((n, p) => n + visualCount(p), 0));
  }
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
      visualStart: 0,
      live: true,
      startedAt: t.runs[last.item.runId]?.start,
    });
  }
  for (const it of waiting) blocks.push({ kind: "user", key: it.key, item: it, waiting: true });
  return blocks;
}

export const visualCount = (p: ReplyPart) => (p.kind === "assistant" ? countVisuals(p.text) : 0);

export type ReplyBlock = Extract<Block, { kind: "reply" }>;

/** 一段回复里第 n 个可视化内容的 id，刷新前后不变。 */
export const visualId = (b: ReplyBlock, n: number) => `${b.runId}:${b.visualStart + n}`;

/** 回复的文字，用于复制。图形由 visualText 换成文字。 */
export function replyText(b: ReplyBlock, visualText: (id: string) => string): string {
  let n = 0;
  return b.parts
    .flatMap((p) => (p.kind === "assistant" ? splitReply(p.text) : []))
    .map((s) => (s.kind === "markdown" ? s.text.trim() : visualText(visualId(b, n++))))
    .filter(Boolean)
    .join("\n\n");
}
