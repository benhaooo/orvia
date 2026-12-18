import type { Item, LiveOutput, TimelineSnapshot, UiEvent } from "./types";
export type { Item } from "./types";

export interface Timeline {
  items: Item[];
  open: string[];
  lastId: number;
  runs: Record<string, { start?: string; end?: string }>;
  liveOutputsByRun: Record<string, LiveOutput[]>;
  liveOutputs: LiveOutput[];
}

export const emptyTimeline = (): Timeline => ({
  items: [],
  open: [],
  lastId: 0,
  runs: {},
  liveOutputsByRun: {},
  liveOutputs: [],
});

export function fromSnapshot(s: TimelineSnapshot): Timeline {
  return {
    items: s.items,
    open: s.open,
    runs: s.runs,
    lastId: s.liveCursor,
    liveOutputsByRun: s.liveOutputsByRun,
    liveOutputs: Object.values(s.liveOutputsByRun).flat(),
  };
}

export function prependSnapshot(current: Timeline, older: TimelineSnapshot): Timeline {
  const keys = new Set(current.items.map((item) => item.key));
  return {
    ...current,
    items: [...older.items.filter((item) => !keys.has(item.key)), ...current.items],
    runs: { ...older.runs, ...current.runs },
  };
}

export function apply(t: Timeline, ev: UiEvent): Timeline {
  if (ev.id <= t.lastId) return t;
  const items = t.items.slice();
  let open = t.open;
  let runs = t.runs;
  let liveOutputsByRun = t.liveOutputsByRun;
  const last = items[items.length - 1];

  switch (ev.type) {
    case "user":
      items.push({
        kind: "user",
        key: `user-${ev.runId}`,
        runId: ev.runId,
        text: ev.data.text,
        name: ev.data.name,
        userId: ev.data.userId,
        via: ev.data.via,
        at: ev.at,
        files: ev.data.files,
      });
      if (ev.runId) open = [...open, ev.runId];
      break;
    case "text":
      if (
        ev.data.seq &&
        items.some(
          (x) => x.kind === "assistant" && x.runId === ev.runId && x.persistedSeq === ev.data.seq,
        )
      )
        break;
      if (last?.kind === "assistant" && !last.persistedSeq && last.runId === ev.runId)
        items[items.length - 1] = { ...last, text: last.text + ev.data.delta };
      else
        items.push({ kind: "assistant", key: `e${ev.id}`, runId: ev.runId, text: ev.data.delta });
      break;
    case "tool_start":
      if (items.some((x) => x.kind === "tool" && x.runId === ev.runId && x.id === ev.data.id))
        break;
      items.push({
        kind: "tool",
        key: `e${ev.id}`,
        runId: ev.runId,
        id: ev.data.id,
        name: ev.data.name,
        label: ev.data.label,
        args: ev.data.args,
        done: false,
        toolKind: ev.data.kind,
        summary: ev.data.summary,
      });
      break;
    case "tool_end": {
      const i = findLastIndex(
        items,
        (x) => x.kind === "tool" && x.runId === ev.runId && x.id === ev.data.id,
      );
      if (i >= 0)
        items[i] = {
          ...(items[i] as Extract<Item, { kind: "tool" }>),
          done: true,
          ok: ev.data.ok,
          output: ev.data.output,
          ms: ev.data.ms,
        };
      break;
    }
    case "confirm": {
      const i = findLastIndex(
        items,
        (x) => x.kind === "confirm" && x.actionId === ev.data.actionId,
      );
      const item: Item = {
        kind: "confirm",
        key: i >= 0 ? items[i].key : `e${ev.id}`,
        actionId: ev.data.actionId,
        title: ev.data.title,
        body: ev.data.body,
        status: ev.data.status,
        detail: ev.data.detail,
      };
      if (i >= 0) items[i] = item;
      else items.push(item);
      break;
    }
    case "files": {
      const i = items.findIndex((x) => x.kind === "files" && x.runId === ev.runId);
      const item: Item = {
        kind: "files",
        key: `files-${ev.runId}`,
        runId: ev.runId,
        files: ev.data.files,
      };
      if (i < 0) items.push(item);
      else items[i] = item;
      break;
    }
    case "outputs":
      if (ev.runId) liveOutputsByRun = { ...liveOutputsByRun, [ev.runId]: ev.data.files ?? [] };
      break;
    case "run_start":
      if (ev.runId) {
        runs = { ...runs, [ev.runId]: { start: ev.at } };
        // 排队等待前一轮回复期间发出的消息，在自己对应 run 开始时移至当前位置
        const i = items.findIndex((x) => x.kind === "user" && x.runId === ev.runId);
        if (i >= 0 && items.slice(i + 1).some((x) => x.kind !== "user"))
          items.push(...items.splice(i, 1));
      }
      break;
    case "run_merged": {
      // 消息已被当前进行中的回复合并吸收：移至实际被采纳的位置，并解除等待态
      open = open.filter((r) => r !== ev.runId);
      const i = items.findIndex((x) => x.kind === "user" && x.runId === ev.runId);
      if (i >= 0) items.push(...items.splice(i, 1));
      break;
    }
    case "title":
      // 标题显示在对话列表里，由 store 收到事件后刷新列表
      break;
    case "run_end":
      open = open.filter((r) => r !== ev.runId);
      if (ev.runId && ev.runId in liveOutputsByRun) {
        liveOutputsByRun = { ...liveOutputsByRun };
        delete liveOutputsByRun[ev.runId];
      }
      if (ev.runId) runs = { ...runs, [ev.runId]: { ...runs[ev.runId], end: ev.at } };
      if (ev.data.aborted)
        items.push({ kind: "notice", key: `e${ev.id}`, level: "info", text: "已停止" });
      else if (ev.data.error)
        items.push({ kind: "notice", key: `e${ev.id}`, level: "error", text: ev.data.error });
      // run 结束时仍未完成的工具调用视为被中断
      for (let i = 0; i < items.length; i++) {
        const x = items[i];
        if (x.kind === "tool" && x.runId === ev.runId && !x.done)
          items[i] = { ...x, done: true, ok: false, output: x.output ?? "已中断" };
      }
      break;
  }
  const liveOutputs =
    liveOutputsByRun === t.liveOutputsByRun
      ? t.liveOutputs
      : Object.values(liveOutputsByRun).flat();
  return { items, open, lastId: ev.id, runs, liveOutputsByRun, liveOutputs };
}

function findLastIndex<T>(xs: T[], f: (x: T) => boolean) {
  for (let i = xs.length - 1; i >= 0; i--) if (f(xs[i])) return i;
  return -1;
}

/** 当前用户发起且仍在进行中的 run（群聊中他人的 run 不可从此处中止）。 */
export function myOpenRuns(t: Timeline, userId: string | undefined): string[] {
  const mine = new Set(
    t.items
      .filter((i) => i.kind === "user" && i.userId === userId && i.runId)
      .map((i) => (i as { runId: string }).runId),
  );
  return t.open.filter((r) => mine.has(r));
}
