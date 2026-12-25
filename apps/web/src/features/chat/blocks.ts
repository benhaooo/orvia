import { countVisuals, splitReply } from "@/features/visuals";

import { anyRunning, isRunning, type Timeline } from "./timeline";
import type { Item, Run } from "./types";

export type UserItem = Extract<Item, { kind: "user" }>;
export type ToolItem = Extract<Item, { kind: "tool" }>;
export type ConfirmItem = Extract<Item, { kind: "confirm" }>;
/** 处理过程中的一步：工具调用，或模型在两次工具调用之间说的话。 */
export type StepItem = Extract<Item, { kind: "tool" | "assistant" }>;
type AssistantItem = Extract<Item, { kind: "assistant" }>;
type ReplyPart = Extract<Item, { kind: "assistant" | "confirm" | "notice" | "files" }>;

export interface ReplyBlock {
  kind: "reply";
  key: string;
  /** 还没有 run 时为 null，例如刚发出的消息在等待开始。 */
  runId: string | null;
  steps: StepItem[];
  /** 最后一次工具调用之后的文字是正式回答；确认卡片、文件和提示无论出现在何时都放在这里。 */
  parts: ReplyPart[];
  /** 同一个 run 里，这一段之前已经有几个可视化内容。 */
  visualStart: number;
  live: boolean;
  writing: boolean;
  startedAt?: string;
  endedAt?: string;
}

export type Block = { kind: "user"; key: string; item: UserItem; waiting?: boolean } | ReplyBlock;

export function toBlocks(t: Timeline): Block[] {
  const blocks: Block[] = [];
  // 没有交给 run 的消息不能把一次回复隔开：已取消的排在当时那次回复后面，等待的排在最后。
  const waiting: UserItem[] = [];
  let cancelled: UserItem[] = [];
  const placeCancelled = () => {
    for (const item of cancelled) blocks.push(userBlock(item), stoppedReply(item));
    cancelled = [];
  };
  let runId: string | null = null;
  for (const it of t.items) {
    if (it.kind === "user" && it.status) {
      (it.status === "waiting" ? waiting : cancelled).push(it);
      continue;
    }
    if (it.runId !== runId) placeCancelled();
    runId = it.runId;
    if (it.kind === "user") blocks.push(userBlock(it));
    else addToReply(blocks, it, runId ? t.runs[runId] : undefined);
  }
  // 消息已经交给 run，但还没有任何内容时，补一段空的回复，显示「思考中」。
  const last = blocks.at(-1);
  if (last?.kind === "user" && runId && !lastReplyOf(blocks, runId)) {
    // 消息交给 run 和 run 开始是先后两次推送，中间一刻还没有这个 run。
    const run = t.runs[runId];
    if (!run?.end) blocks.push({ ...newReply(last.key, runId, run), live: true });
  }
  placeCancelled();

  const busy = anyRunning(t);
  for (const item of waiting) blocks.push({ ...userBlock(item), waiting: busy });
  const next = waiting.at(-1);
  if (next && !busy) blocks.push({ ...newReply(next.key, null), live: true });
  return blocks;
}

const userBlock = (item: UserItem) => ({ kind: "user" as const, key: item.key, item });

const newReply = (key: string, runId: string | null, run?: Run): ReplyBlock => ({
  kind: "reply",
  key: `r-${key}`,
  runId,
  steps: [],
  parts: [],
  visualStart: 0,
  live: isRunning(run),
  writing: false,
  startedAt: run?.start,
  endedAt: run?.end,
});

const stoppedReply = ({ key }: UserItem): ReplyBlock => ({
  ...newReply(key, null),
  parts: [{ kind: "notice", key: `notice-${key}`, runId: null, level: "info", text: "已停止" }],
});

const lastReplyOf = (blocks: Block[], runId: string | null) =>
  blocks.findLast((b): b is ReplyBlock => b.kind === "reply" && b.runId === runId);

/** 把一项放进它那个 run 的回复里。中途并入了消息时，消息后面另起一段。 */
function addToReply(blocks: Block[], it: StepItem | ReplyPart, run: Run | undefined) {
  const before = lastReplyOf(blocks, it.runId);
  let reply = before;
  if (!reply || reply !== blocks.at(-1)) {
    reply = newReply(it.key, it.runId, run);
    if (before) {
      reply.visualStart = before.parts.reduce((n, p) => n + visualCount(p), before.visualStart);
      // 只有最后一段代表仍在进行的部分，并显示整次回复的用时。
      Object.assign(before, {
        live: false,
        writing: false,
        startedAt: undefined,
        endedAt: undefined,
      });
    }
    blocks.push(reply);
  }
  reply.writing = reply.live && it.kind === "assistant";
  if (it.kind !== "tool") {
    reply.parts.push(it);
    return;
  }
  // 工具调用之前说的话都是过程，移入步骤；带图形的留在外面，那是给员工看的内容。
  const isNote = (p: ReplyPart): p is AssistantItem => p.kind === "assistant" && !visualCount(p);
  reply.steps.push(...reply.parts.filter(isNote), it.done || reply.live ? it : interrupted(it));
  reply.parts = reply.parts.filter((p) => !isNote(p));
}

/** run 已经结束而工具还没完成，就是被中断了。 */
const interrupted = (it: ToolItem): ToolItem => ({
  ...it,
  done: true,
  ok: false,
  output: "已中断",
});

export const visualCount = (p: ReplyPart) => (p.kind === "assistant" ? countVisuals(p.text) : 0);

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
