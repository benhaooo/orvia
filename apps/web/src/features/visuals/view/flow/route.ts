// 连线怎么走：横平竖直，从上一层的下边出发，在两层之间拐弯，到下一层的上边；往回的线从外侧绕。
// 坐标都用「顺着走向」（along）和「横着」（across）表示，竖排和横排是同一套算法。

import type { Graph, Spot } from "./graph";

export interface Point {
  along: number;
  across: number;
}

/** 一来一回的两条线各让开这么多。 */
export const PAIR = 10;
/** 实线和虚线到同一个节点时，虚线让开这么多。 */
const ASIDE = 14;
const LEAD = 10;
const TAIL = 16;
const TRACK = 12;
/** 差得很少时直接连成直线，不拐一个很小的弯。 */
const NEAR = 9;

interface Piece {
  edge: number;
  from: Spot;
  to: Spot;
  /** 往回走的那条，画法和往下走的一样，箭头反过来。 */
  reverse: boolean;
  dashed: boolean;
  a: number;
  b: number;
}

interface Net {
  pieces: Piece[];
  low: number;
  high: number;
  track: number;
}

/** 标签放在这一段的哪里：贴近下一层、贴近上一层，还是横线中间。 */
export type Zone = "low" | "high" | "mid";

export interface Labels {
  size: (Point | undefined)[];
  zone: Map<number, Zone>;
  /** 跨层的线，标签放在中间那一层的空位里。 */
  spot: Map<number, Spot>;
}

/** 往回的线里，和另一条正好是一来一回的，两条并排走。 */
export function pairs({ ends, back, spots }: Graph): Map<number, number> {
  const out = new Map<number, number>();
  for (const e of back) {
    const [from, to] = ends[e];
    const other = ends.findIndex(
      ([a, b], i) => a === to && b === from && i !== e && ![...out.values()].includes(i),
    );
    if (other >= 0 && !back.includes(other) && spots[from].rank - spots[to].rank === 1)
      out.set(e, other);
  }
  return out;
}

/** 标签要放在只属于这一条线的那一段上，才看得出说的是哪条。 */
export function zones(
  graph: Graph,
  size: (Point | undefined)[],
  twins: Map<number, number>,
): Labels {
  const zone = new Map<number, Zone>();
  const spot = new Map<number, Spot>();
  for (const list of graph.steps)
    for (const { edge, from, to } of list) {
      if (!size[edge]) continue;
      if (from.node < 0 || to.node < 0) continue;
      const alone = list.filter((s) => s.to === to).length === 1;
      const single = list.filter((s) => s.from === from).length === 1;
      zone.set(edge, alone ? "low" : single ? "high" : "mid");
    }
  for (const [e, other] of twins) if (size[e]) zone.set(e, zone.get(other) ?? "low");
  for (const [edge] of graph.ends.entries()) {
    const through = graph.ranks.flat().filter((s) => s.edge === edge);
    if (size[edge] && through.length > 0) spot.set(edge, through[(through.length - 1) >> 1]);
  }
  return { size, zone, spot };
}

export function route(
  graph: Graph,
  x: number[],
  nodes: Point[],
  labels: Labels,
  twins: Map<number, number>,
  dashed: (edge: number) => boolean,
  /** 一来一回的标签放在线的外侧；横排时线间距刚好够，放在线上。 */
  beside: boolean,
  /** 外侧绕行的线离节点多远。 */
  lane: number,
) {
  const { ranks, steps, ends, spots } = graph;
  const reverseOf = new Map([...twins].map(([e, other]) => [other, e]));
  const gaps = steps.map((list) => {
    const pieces = list.flatMap(({ edge, from, to }): Piece[] => {
      const base = { from, to, a: x[from.id], b: x[to.id] };
      const twin = reverseOf.get(edge);
      if (twin === undefined) return [{ edge, reverse: false, dashed: dashed(edge), ...base }];
      return [
        { edge, reverse: false, dashed: dashed(edge), ...shift(base, -PAIR) },
        { edge: twin, reverse: true, dashed: dashed(twin), ...shift(base, PAIR) },
      ];
    });
    // 同一个节点上有一来一回的线时，其余往下走的线和「去」的那条从同一处出发。
    for (const p of pieces) {
      if (p.reverse || reverseOf.has(p.edge)) continue;
      const others = pieces.filter((q) => q.reverse);
      if (others.some((q) => q.from === p.from)) p.a -= PAIR;
      if (others.some((q) => q.to === p.to)) p.b -= PAIR;
    }
    const single = pieces.filter((p) => !p.reverse && !reverseOf.has(p.edge));
    separate(single, "from", "a", "b");
    separate(single, "to", "b", "a");
    for (const p of pieces)
      if (Math.abs(p.a - p.b) < NEAR) {
        if (p.from.node < 0) p.b = p.a;
        else p.a = p.b;
      }
    return { pieces, nets: tracks(pieces, (e) => !!labels.size[e]) };
  });

  // 往回的线走哪一侧、离多远，要先定下来，两层之间才知道要不要给它留地方。
  const before = ranks.map((): number[] => []);
  const after = ranks.map((): number[] => []);
  const lanes = lanesOf();

  const thick = ranks.map((rank) =>
    Math.max(
      0,
      ...rank.map((s) => {
        const label = s.node < 0 && labels.spot.get(s.edge) === s ? labels.size[s.edge] : undefined;
        return s.node >= 0 ? nodes[s.node].along : label ? label.along + 6 : 0;
      }),
    ),
  );
  const start: number[] = [before[0].length > 0 ? LEAD + before[0].length * TRACK : 0];
  const rows = gaps.map(({ pieces, nets }, r) => {
    const tall = (z: Zone) =>
      Math.max(
        0,
        ...pieces.map((p) => (labels.zone.get(p.edge) === z ? labels.size[p.edge]!.along + 8 : 0)),
      );
    const count = Math.max(0, ...nets.map((n) => n.track + 1));
    const space = tall("mid") > 0 ? Math.max(TRACK, tall("mid")) : TRACK;
    const [high, low] = [tall("high"), tall("low")];
    const ahead = LEAD + after[r].length * TRACK;
    const behind = TAIL + before[r + 1].length * TRACK;
    const inner = high + (count > 0 ? (count - 1) * space : 0) + low + (count > 0 ? 8 : 0);
    const size = Math.max(ahead + inner + behind, beside ? 30 : 38);
    const top = start[r] + thick[r];
    start[r + 1] = top + size;
    const slack = size - ahead - behind - inner;
    const first = top + ahead + high + slack / 2 + (count > 0 ? 4 : 0);
    return { top, end: top + size, ahead, behind, first, space, count };
  });

  const middle = (n: number) => start[spots[n].rank] + thick[spots[n].rank] / 2;
  const points = ends.map((): Point[] => []);
  const at = ends.map((): Point | undefined => undefined);
  for (const [r, { pieces, nets }] of gaps.entries()) {
    const row = rows[r];
    const net = new Map(nets.flatMap((n) => n.pieces.map((p) => [p, n] as const)));
    for (const p of pieces) {
      const list = points[p.edge];
      if (p.from.node >= 0)
        list.push({ along: middle(p.from.node) + nodes[p.from.node].along / 2, across: p.a });
      const track = p.a === p.b ? undefined : row.first + net.get(p)!.track * row.space;
      if (track !== undefined)
        list.push({ along: track, across: p.a }, { along: track, across: p.b });
      if (p.to.node >= 0)
        list.push({ along: middle(p.to.node) - nodes[p.to.node].along / 2, across: p.b });
      const size = labels.size[p.edge];
      const zone = labels.zone.get(p.edge);
      if (!size || !zone) continue;
      const lastTrack = row.count > 0 ? row.first + (row.count - 1) * row.space : row.top;
      const along =
        row.count === 0
          ? (row.top + row.ahead - LEAD + row.end - row.behind + TAIL - 5) / 2
          : zone === "low"
            ? (lastTrack + row.end - row.behind + TAIL - 6) / 2
            : zone === "high"
              ? (row.top + row.ahead - LEAD + row.first) / 2
              : (track ?? lastTrack);
      const line = zone === "low" ? p.b : zone === "high" ? p.a : own(p, net.get(p));
      const paired = p.reverse || reverseOf.has(p.edge);
      const out = paired && beside ? (p.reverse ? 1 : -1) * (size.across / 2 + 5) : 0;
      at[p.edge] = { along, across: line + out };
    }
  }
  for (const [edge, s] of labels.spot)
    at[edge] = { along: start[s.rank] + thick[s.rank] / 2, across: x[s.id] };
  for (const e of twins.keys()) points[e].reverse();

  for (const way of lanes) {
    const [from, to] = ends[way.edge];
    const leave = (n: number, row: number[], sign: 1 | -1): Point[] => {
      const rank = spots[n].rank;
      const edge = sign > 0 ? start[rank] + thick[rank] : start[rank];
      const turn = edge + sign * (LEAD + row.indexOf(way.edge) * TRACK);
      const across = x[spots[n].id] + way.side * Math.min(ASIDE, nodes[n].across / 2 - 6);
      return [
        { along: middle(n) + (sign * nodes[n].along) / 2, across },
        { along: turn, across },
        { along: turn, across: way.at },
      ];
    };
    const beyond = (n: number, off: number): Point[] => {
      const along = middle(n) + off;
      return [
        { along, across: x[spots[n].id] + (way.side * nodes[n].across) / 2 },
        { along, across: way.at },
      ];
    };
    const head = way.behindFrom ? leave(from, after[spots[from].rank], 1) : beyond(from, way.from);
    const tail = way.behindTo ? leave(to, before[spots[to].rank], -1) : beyond(to, way.to);
    points[way.edge] = [...head, ...tail.toReversed()];
    if (labels.size[way.edge])
      at[way.edge] = {
        along: (head.at(-1)!.along + tail.at(-1)!.along) / 2,
        across: way.at,
      };
  }
  return {
    nodes: spots.map((s, n) => ({ along: middle(n), across: x[s.id] })),
    points,
    labels: at,
  };

  function lanesOf() {
    interface Lane {
      edge: number;
      side: 1 | -1;
      at: number;
      half: number;
      top: number;
      end: number;
      /** 同一层还有别的节点挡在外侧时，改从下边（上边）绕出去。 */
      behindFrom: boolean;
      behindTo: boolean;
      from: number;
      to: number;
    }
    const done: Lane[] = [];
    const used = new Map<string, number>();
    const loose = graph.back.filter((e) => !twins.has(e));
    const span = loose.map((e) => spots[ends[e][0]].rank - spots[ends[e][1]].rank);
    const short = loose.map((e, i) => [e, span[i]]).toSorted((a, b) => a[1] - b[1]);
    for (const [edge] of short) {
      const [from, to] = ends[edge];
      const [top, end] = [spots[to].rank, spots[from].rank];
      const half = (labels.size[edge]?.across ?? 0) / 2;
      const options = ([-1, 1] as const).map((side) => {
        const reach = [
          ...ranks
            .slice(top, end + 1)
            .flatMap((rank) =>
              rank.map(
                (s) => side * x[s.id] + (s.node >= 0 ? nodes[s.node].across / 2 : through(s)),
              ),
            ),
          ...gaps.slice(top, end).flatMap(({ pieces }) => pieces.map((p) => outer(p, side))),
          ...done
            .filter((l) => l.side === side && l.top <= end && l.end >= top)
            .map((l) => side * l.at + l.half + 4),
        ];
        const place = Math.max(...reach) + Math.max(lane, half + lane / 2);
        const blocked = (n: number) =>
          ranks[spots[n].rank].some((s) => side * (x[s.id] - x[spots[n].id]) > 0);
        const behindFrom = blocked(from);
        const behindTo = blocked(to);
        const cost =
          2 * place -
          side * (x[spots[from].id] + x[spots[to].id]) +
          (Number(behindFrom) + Number(behindTo)) * 80;
        return { side, at: side * place, behindFrom, behindTo, cost };
      });
      const [left, right] = options;
      const { cost: _, ...best } = right.cost < left.cost - 1 ? right : left;
      const port = (n: number) => {
        const key = `${n}:${best.side}`;
        const k = used.get(key) ?? 0;
        used.set(key, k + 1);
        return k === 0 ? 0 : (k % 2 === 1 ? -9 : 9) * Math.ceil(k / 2);
      };
      const self = from === to;
      if (best.behindFrom) after[spots[from].rank].push(edge);
      if (best.behindTo) before[spots[to].rank].push(edge);
      done.push({
        edge,
        half,
        top,
        end,
        ...best,
        from: self ? 8 : best.behindFrom ? 0 : port(from),
        to: self ? -8 : best.behindTo ? 0 : port(to),
      });
    }
    return done;
  }

  function through(s: Spot) {
    return labels.spot.get(s.edge) === s ? labels.size[s.edge]!.across / 2 : 0;
  }

  /** 这一段连同标签，往外伸到哪里。 */
  function outer(p: Piece, side: 1 | -1) {
    const size = labels.zone.has(p.edge) ? labels.size[p.edge]!.across : 0;
    const paired = p.reverse || reverseOf.has(p.edge);
    const extra = paired && beside ? (p.reverse === side > 0 ? size + 5 : 0) : size / 2;
    return Math.max(side * p.a, side * p.b) + extra;
  }
}

/** 横线上只属于这一条的那一段的中间：汇到同一处的几条，靠近终点的部分是共用的。 */
function own(p: Piece, net?: Net) {
  const splits = net ? net.pieces.every((q) => q.from === p.from) : false;
  const [mine, shared] = splits ? [p.b, p.a] : [p.a, p.b];
  const side = Math.sign(shared - mine);
  const others = (net?.pieces ?? [])
    .filter((q) => q !== p)
    .map((q) => (splits ? q.b : q.a))
    .filter((v) => (v - mine) * side > 1 && (shared - v) * side > 0);
  const until = others.length > 0 ? side * Math.min(...others.map((v) => v * side)) : shared;
  return (mine + until) / 2;
}

const shift = <T extends { a: number; b: number }>(p: T, by: number): T => ({
  ...p,
  a: p.a + by,
  b: p.b + by,
});

/** 实线和虚线接在同一个节点上时，让其中拐弯的那种错开一点，两种线才分得清。 */
function separate(pieces: Piece[], end: "from" | "to", here: "a" | "b", there: "a" | "b") {
  for (const spot of new Set(pieces.map((p) => p[end]))) {
    const list = pieces.filter((p) => p[end] === spot);
    if (spot.node < 0 || new Set(list.map((p) => p.dashed)).size < 2) continue;
    const straight = list.find((p) => Math.abs(p.a - p.b) < NEAR);
    const keep = straight ? straight.dashed : false;
    for (const p of list) if (p.dashed !== keep) p[here] += Math.sign(p[there] - p[here]) * ASIDE;
  }
}

/**
 * 从同一处分出去的，或者汇到同一处的几条，共用一条横线；其余的错开，不会叠在一起分不清。
 * 几个节点都连到同样的几个下级时，合成一条总线，不用画出每一对。
 */
function tracks(pieces: Piece[], labelled: (edge: number) => boolean): Net[] {
  const kind = (p: Piece) => `${p.reverse}${p.dashed}`;
  const nets = new Map<string, Net>();
  for (const p of pieces) {
    const fan = pieces.filter((q) => kind(q) === kind(p) && q.from === p.from);
    const targets = fan.map((q) => q.to.id).toSorted((a, b) => a - b);
    const shared = fan.length > 1 && !fan.some((q) => labelled(q.edge));
    const key =
      kind(p) +
      (shared
        ? `both${targets.join()}`
        : fan.length > 1
          ? `from${p.from.id}`
          : `to${p.to.id}:${p.b}`);
    if (p.a === p.b) continue;
    const net = nets.get(key) ?? { pieces: [], low: Infinity, high: -Infinity, track: -1 };
    net.pieces.push(p);
    net.low = Math.min(net.low, p.a, p.b);
    net.high = Math.max(net.high, p.a, p.b);
    nets.set(key, net);
  }
  const all = [...nets.values()];
  /** a 从上面下来的位置正好是 b 往下走的位置：a 要先拐弯，不然两条竖线会重叠。 */
  const over = (a: Net, b: Net) =>
    a !== b && a.pieces.some((p) => b.pieces.some((q) => Math.abs(p.a - q.b) < 6));
  const left = new Set(all);
  while (left.size > 0) {
    const next = [...left].find((n) => ![...left].some((m) => over(m, n))) ?? [...left][0];
    left.delete(next);
    const taken = all.filter((n) => n.track >= 0);
    let track = Math.max(0, ...taken.filter((n) => over(n, next)).map((n) => n.track + 1));
    while (
      taken.some((n) => n.track === track && n.low < next.high + TRACK && next.low < n.high + TRACK)
    )
      track++;
    next.track = track;
  }
  return all;
}
