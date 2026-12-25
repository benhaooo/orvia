import type { Item, LiveOutput, Push, Run, Snapshot } from "./types";

export interface Timeline {
  items: Item[];
  runs: Record<string, Run>;
  /** 正在制作的成品。 */
  outputs: LiveOutput[];
  lastId: number;
}

export const emptyTimeline = (): Timeline => ({ items: [], runs: {}, outputs: [], lastId: 0 });

export const fromSnapshot = ({ items, runs, outputs, cursor }: Snapshot): Timeline => ({
  items,
  runs,
  outputs,
  lastId: cursor,
});

export function prependSnapshot(current: Timeline, older: Snapshot): Timeline {
  const keys = new Set(current.items.map((item) => item.key));
  return {
    ...current,
    items: [...older.items.filter((item) => !keys.has(item.key)), ...current.items],
    runs: { ...older.runs, ...current.runs },
  };
}

/**
 * 应用一次推送。每一项长什么样、排在哪都由服务端决定，这里只负责放进去。
 * 后端生成快照时按同样的规则补上还没存库的内容（timeline.Apply），两边用同一份用例测试。
 */
export function apply(t: Timeline, push: Push): Timeline {
  if (push.id <= t.lastId) return t;
  const next = { ...t, lastId: push.id };
  switch (push.type) {
    case "put":
      next.items = put(t.items, push.data.item, push.data.move);
      break;
    case "text":
      next.items = append(t.items, push.data);
      break;
    case "run":
      next.runs = { ...t.runs, [push.data.id]: push.data };
      if (push.data.end) next.outputs = [];
      break;
    case "outputs":
      next.outputs = push.data.files;
      break;
    case "title":
      // 标题显示在对话列表里，由 store 收到推送后刷新列表。
      break;
  }
  return next;
}

const isDone = (it: Item) => "done" in it && it.done;

function put(items: Item[], item: Item, move = false): Item[] {
  const i = items.findLastIndex((x) => x.key === item.key);
  if (i < 0) return [...items, item];
  if (isDone(items[i]) && !isDone(item)) return items;
  return move ? [...items.toSpliced(i, 1), item] : items.with(i, item);
}

function append(
  items: Item[],
  { key, runId, delta }: { key: string; runId: string; delta: string },
): Item[] {
  const i = items.findLastIndex((x) => x.key === key);
  if (i < 0) return [...items, { kind: "assistant", key, runId, text: delta, done: false }];
  const it = items[i];
  if (it.kind !== "assistant" || it.done) return items;
  return items.with(i, { ...it, text: it.text + delta });
}

export const isRunning = (r: Run | undefined) => !!r?.start && !r.end;

export const anyRunning = (t: Timeline) => Object.values(t.runs).some(isRunning);

/** 这名成员有没有可以停止的：正在处理他消息的 run，或他还在等待的消息。群聊里别人的不算。 */
export const canStop = (t: Timeline, userId: string | undefined) =>
  Object.values(t.runs).some((r) => isRunning(r) && r.userId === userId) ||
  t.items.some((it) => it.kind === "user" && it.status === "waiting" && it.userId === userId);
