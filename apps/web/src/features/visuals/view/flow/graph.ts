// 分层：每个节点排在第几层、同一层里谁先谁后。

import type { FlowModel } from "./model";

/** 一层里的一个位置：节点，或者一条跨好几层的连线从这里穿过（node 为 -1）。 */
export interface Spot {
  id: number;
  rank: number;
  node: number;
  edge: number;
}

/** 连线在相邻两层之间的一段。 */
export interface Step {
  edge: number;
  from: Spot;
  to: Spot;
}

export interface Graph {
  ranks: Spot[][];
  /** steps[r] 是第 r 层到下一层的各段。 */
  steps: Step[][];
  /** 各节点的位置，顺序和 model.nodes 相同。 */
  spots: Spot[];
  /** 每条连线两端的节点序号。 */
  ends: (readonly [number, number])[];
  /** 往回走的连线，不参与分层。 */
  back: number[];
  /** 不经过它也能到的连线，例如「否，直接跳到最后一步」。 */
  skips: Set<number>;
  /** 从开头走到这个节点、从它走到结尾，最多各经过几步。 */
  above: number[];
  below: number[];
}

export function layers(model: FlowModel): Graph {
  const count = model.nodes.length;
  const index = new Map(model.nodes.map((n, i) => [n.id, i]));
  const ends = model.edges.map((e) => [index.get(e.from)!, index.get(e.to)!] as const);
  const outs: number[][] = model.nodes.map(() => []);
  for (const [e, [from]] of ends.entries()) outs[from].push(e);

  // 沿着连线走，回到还没走完的节点就是往回的线。按给出的先后开始走，所以排在前面的算起点。
  const state = Array<number>(count).fill(0);
  const back: number[] = [];
  const sorted: number[] = [];
  const visit = (u: number) => {
    state[u] = 1;
    for (const e of outs[u]) {
      const v = ends[e][1];
      if (state[v] === 1) back.push(e);
      else if (state[v] === 0) visit(v);
    }
    state[u] = 2;
    sorted.unshift(u);
  };
  for (let i = 0; i < count; i++) if (state[i] === 0) visit(i);

  const isBack = new Set(back);
  const down = outs.map((list) => list.filter((e) => !isBack.has(e)));
  const above = Array<number>(count).fill(0);
  const below = Array<number>(count).fill(0);
  for (const u of sorted)
    for (const e of down[u]) above[ends[e][1]] = Math.max(above[ends[e][1]], above[u] + 1);
  for (const u of sorted.toReversed())
    for (const e of down[u]) below[u] = Math.max(below[u], below[ends[e][1]] + 1);

  const rank = [...above];
  const hasParent = new Set(down.flat().map((e) => ends[e][1]));
  const linked = new Set(ends.flat());
  const last = Math.max(...rank);
  for (let u = 0; u < count; u++) {
    // 没有上级的节点紧挨着它的下级，不用都排在最上面。
    if (!hasParent.has(u) && down[u].length > 0)
      rank[u] = Math.min(...down[u].map((e) => rank[ends[e][1]])) - 1;
    if (!linked.has(u)) rank[u] = last + 1;
  }

  const skips = new Set<number>();
  for (const [e, [from, to]] of ends.entries())
    if (!isBack.has(e) && rank[to] - rank[from] > 1 && reaches(down, ends, from, to, e))
      skips.add(e);

  let id = 0;
  const ranks: Spot[][] = Array.from({ length: Math.max(...rank) + 1 }, () => []);
  const steps: Step[][] = ranks.slice(1).map(() => []);
  const spots = model.nodes.map((_, node): Spot => ({
    id: id++,
    rank: rank[node],
    node,
    edge: -1,
  }));
  const placed = new Set<number>();
  const put = (u: number) => {
    if (placed.has(u)) return;
    placed.add(u);
    ranks[rank[u]].push(spots[u]);
    for (const e of down[u]) {
      const to = spots[ends[e][1]];
      let from = spots[u];
      for (let r = rank[u] + 1; r < to.rank; r++) {
        const spot: Spot = { id: id++, rank: r, node: -1, edge: e };
        ranks[r].push(spot);
        steps[r - 1].push({ edge: e, from, to: spot });
        from = spot;
      }
      steps[to.rank - 1].push({ edge: e, from, to });
      put(ends[e][1]);
    }
  };
  for (let i = 0; i < count; i++) put(i);
  return { ranks: untangle(ranks, steps), steps, spots, ends, back, skips, above, below };
}

function reaches(down: number[][], ends: Graph["ends"], from: number, to: number, except: number) {
  const seen = new Set<number>();
  const go = (u: number): boolean =>
    down[u].some((e) => {
      const v = ends[e][1];
      if (e === except || seen.has(v)) return false;
      seen.add(v);
      return v === to || go(v);
    });
  return go(from);
}

/** 调整同一层里的先后，减少交叉。交叉没有变少就保持给出的先后，读起来才和文字对得上。 */
function untangle(ranks: Spot[][], steps: Step[][]): Spot[][] {
  let best = ranks;
  let fewest = crossings(ranks, steps);
  let current = ranks;
  for (let round = 0; round < 8 && fewest > 0; round++) {
    const downward = round % 2 === 0;
    const next = current.map((r) => [...r]);
    const order = downward ? next.keys() : [...next.keys()].toReversed();
    for (const r of order) {
      const at = positions(next);
      const near = (downward ? steps[r - 1] : steps[r]) ?? [];
      const key = new Map(
        next[r].map((s, i) => {
          const others = near
            .filter((t) => (downward ? t.to : t.from) === s)
            .map((t) => at.get(downward ? t.from : t.to)!);
          return [s, others.length > 0 ? others.reduce((a, b) => a + b) / others.length : i];
        }),
      );
      next[r].sort((a, b) => key.get(a)! - key.get(b)!);
    }
    current = next;
    const now = crossings(next, steps);
    if (now < fewest) [best, fewest] = [next, now];
  }
  return best;
}

const positions = (ranks: Spot[][]) =>
  new Map(ranks.flatMap((r) => r.map((s, i) => [s, i] as const)));

function crossings(ranks: Spot[][], steps: Step[][]): number {
  const at = positions(ranks);
  let total = 0;
  for (const list of steps)
    for (const [i, a] of list.entries())
      for (const b of list.slice(i + 1))
        if ((at.get(a.from)! - at.get(b.from)!) * (at.get(a.to)! - at.get(b.to)!) < 0) total++;
  return total;
}
