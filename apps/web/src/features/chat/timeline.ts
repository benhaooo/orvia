import type { DeliveredFile, UiEvent } from "./types";

export interface ToolSource {
  title: string;
  url?: string;
  snippet?: string;
}

export type ConfirmStatus = "pending" | "confirmed" | "cancelled" | "expired" | "done" | "failed";

export type Item =
  | { kind: "user"; key: string; runId: string | null; text: string; name: string; userId: string | null; via: "web" | "feishu" | "scheduled"; at: string; files?: { id: string; name: string; size: number }[] }
  | { kind: "assistant"; key: string; runId: string | null; text: string }
  | {
      kind: "tool";
      key: string;
      runId: string | null;
      id: string;
      name: string;
      label: string;
      args: any;
      done: boolean;
      ok?: boolean;
      output?: string;
      ms?: number;
      /** From the tool's description (server tooldesc): search | read | send | write. */
      toolKind?: string;
      /** The argument the description names, for the activity line. */
      summary?: string;
      /** Documents the result points to (connectors that send them). */
      sources?: ToolSource[];
    }
  | { kind: "confirm"; key: string; actionId: string; title: string; body: string; status: ConfirmStatus; detail?: string }
  | { kind: "notice"; key: string; level: "info" | "error"; text: string }
  | { kind: "files"; key: string; runId: string | null; files: DeliveredFile[] };

export interface Timeline {
  items: Item[];
  open: string[];
  lastId: number;
  runs: Record<string, { start?: string; end?: string }>;
  liveOutputs: LiveOutput[];
}

export interface LiveOutput {
  path: string;
  name: string;
  size: number;
  modified: string;
}

export const emptyTimeline = (): Timeline => ({ items: [], open: [], lastId: 0, runs: {}, liveOutputs: [] });

export function apply(t: Timeline, ev: UiEvent): Timeline {
  if (ev.id <= t.lastId) return t;
  const items = t.items.slice();
  let open = t.open;
  let runs = t.runs;
  let liveOutputs = t.liveOutputs;
  const d = ev.data ?? {};
  const last = items[items.length - 1];

  switch (ev.type) {
    case "user":
      items.push({ kind: "user", key: `e${ev.id}`, runId: ev.runId, text: d.text, name: d.name, userId: d.userId ?? null, via: d.via ?? "web", at: ev.at, files: d.files });
      if (ev.runId) open = [...open, ev.runId];
      break;
    case "text":
      if (last?.kind === "assistant" && last.runId === ev.runId) items[items.length - 1] = { ...last, text: last.text + d.delta };
      else items.push({ kind: "assistant", key: `e${ev.id}`, runId: ev.runId, text: d.delta });
      break;
    case "tool_start":
      items.push({ kind: "tool", key: `e${ev.id}`, runId: ev.runId, id: d.id, name: d.name, label: d.label, args: d.args, done: false, toolKind: d.kind, summary: d.summary });
      break;
    case "tool_end": {
      const i = findLastIndex(items, (x) => x.kind === "tool" && x.id === d.id);
      if (i >= 0) items[i] = { ...(items[i] as Extract<Item, { kind: "tool" }>), done: true, ok: d.ok, output: d.output, ms: d.ms, sources: d.sources };
      break;
    }
    case "confirm": {
      const i = findLastIndex(items, (x) => x.kind === "confirm" && x.actionId === d.actionId);
      const item: Item = { kind: "confirm", key: i >= 0 ? items[i].key : `e${ev.id}`, actionId: d.actionId, title: d.title, body: d.body, status: d.status, detail: d.detail };
      if (i >= 0) items[i] = item;
      else items.push(item);
      break;
    }
    case "files":
      items.push({ kind: "files", key: `e${ev.id}`, runId: ev.runId, files: d.files ?? [] });
      break;
    case "outputs":
      liveOutputs = d.files ?? [];
      break;
    case "run_start":
      if (ev.runId) {
        runs = { ...runs, [ev.runId]: { start: ev.at } };
        // A message that waited while another reply went on moves to where its own reply starts.
        const i = items.findIndex((x) => x.kind === "user" && x.runId === ev.runId);
        if (i >= 0 && items.slice(i + 1).some((x) => x.kind !== "user")) items.push(...items.splice(i, 1));
      }
      break;
    case "run_merged": {
      // Taken into the reply going on: shown where that reply picked it up, and no longer waiting.
      open = open.filter((r) => r !== ev.runId);
      const i = items.findIndex((x) => x.kind === "user" && x.runId === ev.runId);
      if (i >= 0) items.push(...items.splice(i, 1));
      break;
    }
    case "run_end":
      open = open.filter((r) => r !== ev.runId);
      liveOutputs = [];
      if (ev.runId) runs = { ...runs, [ev.runId]: { ...runs[ev.runId], end: ev.at } };
      if (d.aborted) items.push({ kind: "notice", key: `e${ev.id}`, level: "info", text: "已停止" });
      else if (d.error) items.push({ kind: "notice", key: `e${ev.id}`, level: "error", text: d.error });
      // Tools still spinning when a run ends were cut off.
      for (let i = 0; i < items.length; i++) {
        const x = items[i];
        if (x.kind === "tool" && !x.done) items[i] = { ...x, done: true, ok: false, output: x.output ?? "已中断" };
      }
      break;
  }
  return { items, open, lastId: ev.id, runs, liveOutputs };
}

function findLastIndex<T>(xs: T[], f: (x: T) => boolean) {
  for (let i = xs.length - 1; i >= 0; i--) if (f(xs[i])) return i;
  return -1;
}

/** Runs still going that this user started (others in a group chat can't be stopped from here). */
export function myOpenRuns(t: Timeline, userId: string | undefined): string[] {
  const mine = new Set(t.items.filter((i) => i.kind === "user" && i.userId === userId && i.runId).map((i) => (i as { runId: string }).runId));
  return t.open.filter((r) => mine.has(r));
}
