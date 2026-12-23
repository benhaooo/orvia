// 每一层里各个位置的左右坐标：主线排成一条直线，分叉和汇合居中，互不重叠。

import type { Graph, Spot, Step } from "./graph";

const ROUNDS = 400;
const PASSES = 8;

/** half 是一个位置占的一半宽度；apart 是相邻两个之间的空隙。返回按 Spot.id 取的中心坐标。 */
export function align(
  graph: Graph,
  dashed: (edge: number) => boolean,
  half: (s: Spot) => number,
  apart: (a: Spot, b: Spot) => number,
): number[] {
  const { ranks, steps } = graph;
  const all = ranks.flat();
  // 排成一条直线的几个位置合成一组，一起移动。
  const group = all.map((_, i) => i);
  const root = (i: number): number => (group[i] === i ? i : (group[i] = root(group[i])));
  const straight = new Set(chains(graph, dashed));
  for (const { from, to } of straight) group[root(from.id)] = root(to.id);
  const of = (s: Spot) => root(s.id);

  const x = Array<number>(all.length).fill(0);
  for (const rank of ranks) {
    let at = 0;
    const own = rank.map((s, i) => {
      at += i > 0 ? half(rank[i - 1]) + apart(rank[i - 1], s) + half(s) : 0;
      return at;
    });
    for (const [i, s] of rank.entries()) x[of(s)] += (own[i] - at / 2) * 0.5;
  }

  const walls = ranks.flatMap((rank) =>
    rank.slice(1).map((b, i) => {
      const a = rank[i];
      return { a: of(a), b: of(b), least: half(a) + apart(a, b) + half(b) };
    }),
  );
  const pulls = steps.flat().flatMap(({ edge, from, to }) => {
    const [a, b] = [of(from), of(to)];
    const weight = from.node < 0 || to.node < 0 ? 0.25 : dashed(edge) ? 0.5 : 1;
    return a === b ? [] : [{ a, b, weight }];
  });
  // 相当于每条连线是一根弹簧，每个间距是一堵墙，求整体最松弛的位置。
  const load = Array<number>(all.length).fill(0);
  for (const { a, b, weight } of pulls) for (const i of [a, b]) load[i] += weight;
  const rate = 1 / Math.max(1, ...load);
  const move = new Float64Array(all.length);
  const times = new Uint8Array(all.length);
  const shift = (average: boolean) => {
    for (let i = 0; i < move.length; i++) if (move[i]) x[i] += move[i] / (average ? times[i] : 1);
    move.fill(0);
    times.fill(0);
  };
  const push = (i: number, by: number) => {
    move[i] += by;
    times[i]++;
  };
  for (let round = 0; round < ROUNDS; round++) {
    // 每一步都用同一时刻的坐标，左右才对称。
    for (const { a, b, weight } of pulls) {
      const by = (x[b] - x[a]) * weight * rate * 0.5;
      push(a, by);
      push(b, -by);
    }
    shift(false);
    for (let pass = 0; pass < PASSES; pass++) {
      for (const { a, b, least } of walls) {
        const short = least - (x[b] - x[a]);
        if (short <= 0) continue;
        push(a, -short / 2);
        push(b, short / 2);
      }
      shift(true);
    }
  }
  // 收尾：剩下的细小重叠往右推开。
  for (let pass = 0; pass < all.length; pass++) {
    let moved = false;
    for (const { a, b, least } of walls)
      if (x[b] - x[a] < least - 0.01) {
        x[b] = x[a] + least;
        moved = true;
      }
    if (!moved) break;
  }
  const out: number[] = [];
  for (const s of all) out[s.id] = x[of(s)];
  return out;
}

/** 要排成直线的各段：每个节点往下选一条主线，跨层的连线自己也要直。互相交叉的只留先选的。 */
function chains(graph: Graph, dashed: (edge: number) => boolean): Step[] {
  const { ranks, steps, ends, back, skips, above, below } = graph;
  const isBack = new Set(back);
  const forward = [...ends.keys()].filter((e) => !isBack.has(e) && !skips.has(e));
  const at = new Map(ranks.flatMap((r) => r.map((s, i) => [s, i] as const)));
  /** 几条里选一条当主线：两条时选后面（或前面）步骤多的，一样多就都不选，居中放。 */
  const main = (list: number[], length: (e: number) => number, place: (e: number) => number) => {
    const solid = list.filter((e) => !dashed(e));
    const few = solid.length > 0 ? solid : list;
    if (few.length < 2) return few[0];
    // 三条以上时居中最匀称：有正中间的一条就对准它，没有就都不对准。
    if (few.length > 2) return few.toSorted((a, b) => place(a) - place(b))[(few.length - 1) / 2];
    const [first, second] = few.toSorted((a, b) => length(b) - length(a));
    return length(first) === length(second) ? undefined : first;
  };
  const down = new Map<number, number | undefined>();
  const up = new Map<number, number | undefined>();
  const start = new Map(steps.flat().map((s) => [`${s.edge}:${s.from.rank}`, s]));
  const first = (e: number) => at.get(start.get(`${e}:${graph.spots[ends[e][0]].rank}`)!.to)!;
  const last = (e: number) => at.get(start.get(`${e}:${graph.spots[ends[e][1]].rank - 1}`)!.from)!;
  for (const u of graph.spots.keys()) {
    down.set(
      u,
      main(
        forward.filter((e) => ends[e][0] === u),
        (e) => below[ends[e][1]],
        first,
      ),
    );
    up.set(
      u,
      main(
        forward.filter((e) => ends[e][1] === u),
        (e) => above[ends[e][0]],
        last,
      ),
    );
  }
  // 跨层的线分段看：从节点出来的一段看它是不是下面的主线，进节点的一段看它是不是上面的主线。
  const isMain = ({ edge, from, to }: Step) =>
    (from.node < 0 || down.get(from.node) === edge) && (to.node < 0 || up.get(to.node) === edge);
  return steps.flatMap((list) => {
    const taken: Step[] = [];
    const candidates = [
      ...list.filter((s) => isMain(s) && (s.from.node >= 0 || s.to.node >= 0)),
      ...list.filter((s) => s.from.node < 0 && s.to.node < 0),
    ];
    for (const s of candidates) {
      const crosses = taken.some(
        (t) => (at.get(s.from)! - at.get(t.from)!) * (at.get(s.to)! - at.get(t.to)!) <= 0,
      );
      if (!crosses) taken.push(s);
    }
    return taken;
  });
}
