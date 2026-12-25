import type { GEdge, GNode } from "./engine";
import type { AtlasData } from "./types";

export interface LNode extends GNode {
  label: string;
  sub?: string;
  icon?: string;
  avatarUrl?: string | null;
  compact?: boolean;
}

export interface Layout {
  headers: { x: number; y: number; label: string }[];
  nodes: LNode[];
  edges: GEdge[];
  vertical: boolean;
  byId: Map<string, LNode>;
}

const insets = (vertical: boolean, statsOnStage: boolean) => ({
  top: statsOnStage ? (vertical ? 104 : 128) : 64,
  bottom: 84,
});

/** 纵向布局时，一个资源的名字大约占这么宽。 */
const LABEL_WIDTH = 66;

/** 按对数把调用量映射到连线粗细，0 表示不画。 */
const norm = (v: number, max: number) =>
  max > 0 && v > 0 ? 0.15 + 0.85 * (Math.log1p(v) / Math.log1p(max)) : 0;

export function layout(
  data: AtlasData,
  w: number,
  h: number,
  opts: { demoPeople: AtlasData["people"] | null; statsOnStage: boolean },
): Layout {
  // 仅在画布宽度确实较窄（如手机端）时改为纵向堆叠，其余情况保持横向分栏布局。
  const vertical = w < 640;
  const { top, bottom } = insets(vertical, opts.statsOnStage);
  const usable = Math.max(240, h - top - bottom);
  const cx = w / 2;
  const cy = top + usable / 2;
  const ax = Math.min(w / 2 - 112, 600);
  const nodes: LNode[] = [];
  const edges: GEdge[] = [];
  const headers = vertical
    ? []
    : [
        { x: cx - ax, label: "成员" },
        { x: cx - ax * 0.5, label: "入口" },
        { x: cx, label: "智能体" },
        { x: cx + ax * 0.8, label: "资源" },
      ].map((header) => ({ ...header, y: top - 14 }));

  nodes.push({
    id: "core",
    kind: "core",
    x: cx,
    y: vertical ? top + usable * 0.5 : cy,
    r: 44,
    hw: 44,
    hh: 44,
    label: "Orvia",
    sub: data.agents.length === 1 ? data.agents[0].name : `${data.agents.length} 个智能体`,
  });

  const peopleSrc = opts.demoPeople ?? data.people;
  const shown = peopleSrc.slice(0, vertical ? 4 : 10);
  const shownIds = new Set(shown.map((p) => p.id));
  const others = data.flows.filter((f) => !f.userId || !shownIds.has(f.userId));
  const othersRuns = others.reduce((a, f) => a + f.runs, 0);
  const othersCount = new Set(others.filter((f) => f.userId).map((f) => f.userId)).size;
  const people: Omit<LNode, "x" | "y">[] = shown.map((p) => ({
    id: `p:${p.id}`,
    kind: "person",
    r: 16,
    label: p.name,
    sub: p.runs ? `${p.runs} 次` : undefined,
    avatarUrl: p.avatarUrl,
    compact: vertical,
  }));
  if (!opts.demoPeople && (othersRuns > 0 || data.totals.members > shown.length)) {
    people.push({
      id: "p:others",
      kind: "person",
      r: 16,
      label: othersCount ? `其他 ${othersCount} 人` : "其他成员",
      sub: othersRuns ? `${othersRuns} 次` : undefined,
      compact: vertical,
    });
  }

  const entries: Omit<LNode, "x" | "y">[] = data.entries.map((e) => ({
    id: `e:${e.id}`,
    kind: "entry",
    ...(vertical ? { r: 20 } : { r: 22, hw: 64, hh: 18 }),
    label: e.label,
    sub: e.runs ? String(e.runs) : undefined,
    icon: e.icon,
    compact: vertical,
  }));

  const connected = data.resources.filter((r) => r.connected).toSorted((a, b) => b.calls - a.calls);
  const ghosts = vertical ? [] : data.resources.filter((r) => !r.connected);
  const resources: Omit<LNode, "x" | "y">[] = [...connected, ...ghosts].map((r) => ({
    id: `r:${r.id}`,
    kind: "resource",
    ...(vertical ? { r: 22 } : { r: 26, hw: 86, hh: 25 }),
    ghost: !r.connected,
    label: r.label,
    sub: r.connected ? (r.calls ? `${r.calls} 次调用` : "已接入") : "可接入",
    icon: r.icon,
    compact: vertical,
  }));

  if (vertical) {
    row(people, w, top + 16, 22, nodes);
    row(entries, w, top + usable * 0.26, 10, nodes);
    // 一行放不下时排成两行，否则名字会叠在一起。
    const perRow = Math.floor((w - 28) / LABEL_WIDTH);
    if (resources.length <= perRow) row(resources, w, top + usable * 0.84, -16, nodes);
    else {
      const half = Math.ceil(resources.length / 2);
      row(resources.slice(0, half), w, top + usable * 0.78, -16, nodes);
      row(resources.slice(half), w, top + usable * 0.95, -16, nodes);
    }
  } else {
    column(people, cx - ax, cy, Math.min(52, usable / Math.max(1, people.length)), 30, nodes);
    column(
      entries,
      cx - ax * 0.5,
      cy,
      Math.min(66, usable / Math.max(1, entries.length)),
      14,
      nodes,
    );
    column(
      resources,
      cx + ax * 0.8,
      cy,
      Math.min(68, usable / Math.max(1, resources.length)),
      -30,
      nodes,
    );
  }

  const byId = new Map(nodes.map((n) => [n.id, n]));
  const personOf = (userId: string | null) =>
    userId && byId.has(`p:${userId}`) ? `p:${userId}` : byId.has("p:others") ? "p:others" : null;
  const pe = new Map<string, number>();
  for (const f of data.flows) {
    const p = personOf(f.userId);
    if (p) pe.set(`${p}>e:${f.entry}`, (pe.get(`${p}>e:${f.entry}`) ?? 0) + f.runs);
  }
  if (opts.demoPeople)
    opts.demoPeople.forEach((p, i) => pe.set(`p:${p.id}>e:${data.entries[i % 3]?.id ?? "web"}`, 1));
  const maxPe = Math.max(0, ...pe.values());
  for (const [key, v] of pe) {
    const [from, to] = key.split(">");
    edges.push({ from, to, weight: norm(v, maxPe) });
  }
  const maxEntry = Math.max(0, ...data.entries.map((e) => e.runs));
  for (const e of data.entries)
    edges.push({
      from: `e:${e.id}`,
      to: "core",
      weight: norm(e.runs, maxEntry) || (opts.demoPeople ? 0.3 : 0.05),
    });
  const maxRes = Math.max(0, ...connected.map((r) => r.calls));
  for (const r of data.resources) {
    if (!byId.has(`r:${r.id}`)) continue;
    edges.push(
      r.connected
        ? { from: "core", to: `r:${r.id}`, weight: norm(r.calls, maxRes) || 0.12 }
        : { from: "core", to: `r:${r.id}`, weight: 0, ghost: true },
    );
  }
  return { headers, nodes, edges, vertical, byId };
}

function column(
  items: Omit<LNode, "x" | "y">[],
  x: number,
  cy: number,
  gap: number,
  bow: number,
  out: LNode[],
) {
  const n = items.length;
  items.forEach((it, i) => {
    const off = (i - (n - 1) / 2) * gap;
    const k = n > 1 ? off / (((n - 1) / 2) * gap) : 0;
    out.push({ ...it, x: x + k * k * bow, y: cy + off });
  });
}

function row(items: Omit<LNode, "x" | "y">[], w: number, y: number, bow: number, out: LNode[]) {
  const n = items.length;
  const gap = Math.min(96, (w - 28) / Math.max(1, n));
  items.forEach((it, i) => {
    const off = (i - (n - 1) / 2) * gap;
    const k = n > 1 ? off / (((n - 1) / 2) * gap) : 0;
    out.push({ ...it, x: w / 2 + off, y: y + k * k * bow });
  });
}

export function focusOf(g: Layout, id: string) {
  const nodes = new Set([id]);
  const edges = new Set<string>();
  const add = (from: string, to: string) => {
    edges.add(`${from}>${to}`);
    nodes.add(from);
    nodes.add(to);
  };
  for (const e of g.edges) if (e.from === id || e.to === id) add(e.from, e.to);
  if (g.byId.get(id)?.kind === "person")
    for (const e of g.edges) if (nodes.has(e.from) && e.to === "core") add(e.from, e.to);
  return { nodes, edges };
}
