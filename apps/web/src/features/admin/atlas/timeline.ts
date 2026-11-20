import type { Act, AtlasData } from "./types";

/** Real activity, in order, with display times: long quiet gaps are squeezed, a run's own steps keep their rhythm. */
export function buildTimeline(data: AtlasData) {
  const acts: { real: Date; act: Act }[] = [];
  const userOf = new Map(data.replay.runs.map((r) => [r.id, r.userId]));
  for (const r of data.replay.runs) {
    acts.push({ real: new Date(r.at), act: { type: "run", runId: r.id, userId: r.userId, entry: r.entry } });
    if (r.finishedAt) acts.push({ real: new Date(r.finishedAt), act: { type: "done", runId: r.id, userId: r.userId, status: r.status } });
  }
  for (const t of data.replay.tools) {
    acts.push({ real: new Date(t.at), act: { type: "tool", runId: t.runId, userId: userOf.get(t.runId) ?? null, tool: t.tool, ok: t.ok } });
  }
  // Same timestamp: run before its tools before its end.
  const rank = { run: 0, tool: 1, done: 2 };
  acts.sort((a, b) => a.real.getTime() - b.real.getTime() || rank[a.act.type] - rank[b.act.type]);
  let t = 600;
  return acts.map((a, i) => {
    if (i > 0) {
      const gap = (a.real.getTime() - acts[i - 1].real.getTime()) / 1000;
      t += a.act.type === "run" ? Math.min(2200, Math.max(900, gap * 40)) : Math.min(1200, Math.max(120, gap * 150));
    }
    return { t, real: a.real, act: a.act };
  });
}
