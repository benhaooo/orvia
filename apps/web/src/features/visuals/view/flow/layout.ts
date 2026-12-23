import { lineCount, textWidth } from "../measure";
import { align } from "./align";
import { layers, type Spot } from "./graph";
import type { Direction, FlowEdge, FlowModel, FlowNode } from "./model";
import { PAIR, pairs, route, zones, type Point } from "./route";

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface FlowLayout {
  width: number;
  height: number;
  /** rows 是节点里的小方块，每行放哪几个；pad 是左右内边距。 */
  nodes: (Box & { node: FlowNode; rows: string[][]; pad: number })[];
  edges: {
    edge: FlowEdge;
    path: string;
    /** 线的末端，angle 是到达时的方向，箭头照着它转。 */
    end: { x: number; y: number; angle: number };
    /** x、y 是标签的中心。 */
    label?: Box;
  }[];
}

const FONT = 13.5;
const LINE = 19;
const NOTE_LINE = 17;
const PAD = 14;
const QUEUE_GAP = 10;
const CORNER = 8;
/** 节点里的小方块。 */
export const CHIP = { height: 24, gap: 6, pad: 8 };

/** 排得多松。宽度不够时依次换更紧的。 */
interface Density {
  /** 节点里一行最宽的文字，超过就折行。 */
  wrap: number;
  /** 线上的标签一行最宽多少。 */
  label: number;
  /** 相邻两个节点、节点和线之间的空隙。 */
  gap: number;
  pad: number;
}
const ROOMY = { label: Infinity, gap: 24, pad: PAD };
const TIGHT = { gap: 12, pad: 8 };
const DENSITY: Record<Direction, Density[]> = {
  right: [{ ...ROOMY, wrap: 112, gap: 18 }],
  down: [
    { ...ROOMY, wrap: 176 },
    { ...ROOMY, wrap: 140 },
    { ...ROOMY, wrap: 112 },
    { ...TIGHT, wrap: 112, label: 72 },
    { ...TIGHT, wrap: 84, label: 72 },
    { ...TIGHT, wrap: 66, label: 60 },
  ],
};

/** 给每个节点算位置，互不重叠；主线排直，连线横平竖直。 */
export function layout(
  model: FlowModel,
  direction: Direction,
  density = DENSITY[direction][0],
): FlowLayout {
  const down = direction === "down";
  const graph = layers(model);
  const twins = pairs(graph);
  const dashed = (e: number) => model.edges[e].dashed;
  const turn = (width: number, height: number): Point =>
    down ? { along: height, across: width } : { along: width, across: height };
  const boxes = model.nodes.map((n) => size(n, density.wrap, density.pad));
  const nodes = boxes.map((b) => turn(b.width, b.height));
  const signs = model.edges.map((e) => (e.label ? sign(e.label, density.label) : undefined));
  const labels = zones(
    graph,
    signs.map((s) => s && turn(s.width, s.height)),
    twins,
  );
  const paired = new Set([...twins].flat());
  // 节点自己的宽度，加上挂在它上方或下方的标签。
  const half = (s: Spot) => {
    if (s.node < 0) return labels.spot.get(s.edge) === s ? labels.size[s.edge]!.across / 2 : 0;
    let most = nodes[s.node].across / 2;
    for (const [edge, zone] of labels.zone) {
      const [from, to] = graph.ends[edge];
      const column = twins.has(edge) || zone !== "high" ? to : from;
      if ((twins.has(edge) ? from : column) !== s.node) continue;
      const { across } = labels.size[edge]!;
      most = Math.max(
        most,
        paired.has(edge) ? PAIR + (down ? across + 5 : across / 2) : across / 2,
      );
    }
    return most;
  };
  const lane = Math.min(density.gap, 16);
  const x = align(graph, dashed, half, (a, b) => (a.node < 0 || b.node < 0 ? lane : density.gap));
  const drawn = route(graph, x, nodes, labels, twins, dashed, down, lane);

  const marks = drawn.labels.flatMap((at, i) => (at ? [{ at, size: labels.size[i]! }] : []));
  const edges = [...drawn.nodes.map((at, i) => ({ at, size: nodes[i] })), ...marks];
  const lines = drawn.points.flat();
  const reach = (key: keyof Point, side: 1 | -1) =>
    side *
    Math.max(
      ...edges.map(({ at, size: s }) => side * at[key] + s[key] / 2),
      ...lines.map((p) => side * p[key]),
    );
  const [along, across] = [reach("along", -1) - 1, reach("across", -1) - 1];
  const spot = (p: Point) =>
    down
      ? { x: round(p.across - across), y: round(p.along - along) }
      : { x: round(p.along - along), y: round(p.across - across) };
  const corner = spot({ along: reach("along", 1) + 1, across: reach("across", 1) + 1 });
  return {
    width: Math.ceil(corner.x),
    height: Math.ceil(corner.y),
    nodes: model.nodes.map((node, i) => {
      const at = spot(drawn.nodes[i]);
      const box = boxes[i];
      return { ...box, x: at.x - box.width / 2, y: at.y - box.height / 2, node };
    }),
    edges: model.edges.map((edge, i) => {
      const points = drawn.points[i].map(spot);
      const [before, last] = points.slice(-2);
      const angle = Math.round((Math.atan2(last.y - before.y, last.x - before.x) * 180) / Math.PI);
      const at = drawn.labels[i];
      return {
        edge,
        path: line(points),
        end: { ...last, angle },
        label: at && { ...spot(at), ...signs[i]! },
      };
    }),
  };
}

/** 宽度放得下时横着排，读起来最顺；放不下改为竖排，还放不下就让每个节点窄一些。 */
export function fit(model: FlowModel, width: number): FlowLayout {
  if (model.edges.length === 0) return queue(model, width);
  if (model.direction !== "down") {
    const across = layout(model, "right");
    // 横排只有一两层却很高时，说明更适合竖着看。
    if (across.width <= width && (model.direction || across.height <= 320)) return across;
  }
  let drawn = layout(model, "down");
  for (const density of DENSITY.down.slice(1)) {
    if (drawn.width <= width) break;
    drawn = layout(model, "down", density);
  }
  return drawn;
}

/** 连线还没写完时，节点先从左到右依次排开。每来一条连线就重排一次的话，图会一直跳。 */
export function queue(model: FlowModel, width: number): FlowLayout {
  let [x, y, row] = [0, 0, 0];
  const nodes = model.nodes.map((node) => {
    const box = size(node, DENSITY.down[0].wrap, PAD);
    if (x > 0 && x + box.width > width) [x, y, row] = [0, y + row + QUEUE_GAP, 0];
    const placed = { ...box, x, y, node };
    x += box.width + QUEUE_GAP;
    row = Math.max(row, box.height);
    return placed;
  });
  return { width, height: y + row, nodes, edges: [] };
}

/** 线上的标签，长的折成几行。 */
function sign(label: string, wrap: number) {
  const full = textWidth(label, 12);
  return {
    width: Math.min(full, wrap) + 16,
    height: lineCount(label, 12, wrap) * NOTE_LINE + 2,
  };
}

function size(n: FlowNode, wrap: number, space: number) {
  const chip = (s: string) => textWidth(s, 12) + CHIP.pad * 2;
  const rows: string[][] = [];
  let widest = Math.max(textWidth(n.label, FONT), n.note ? textWidth(n.note, 12) : 0);
  widest = Math.min(widest, wrap);
  let at = 0;
  for (const item of n.items) {
    const w = chip(item);
    if (rows.length === 0 || at + CHIP.gap + w > Math.max(wrap * 1.4, widest)) {
      rows.push([]);
      at = -CHIP.gap;
    }
    rows.at(-1)!.push(item);
    at += CHIP.gap + w;
    widest = Math.max(widest, at);
  }
  const pad = n.decision ? space + 8 : space;
  return {
    rows,
    pad,
    // 多留 2px，免得估算的宽度略小时最后一个字折行。
    width: Math.max(widest + 2, 36) + pad * 2,
    height:
      lineCount(n.label, FONT, wrap) * LINE +
      (n.note ? lineCount(n.note, 12, wrap) * NOTE_LINE : 0) +
      rows.length * (CHIP.height + CHIP.gap) +
      16,
  };
}

/** 依次连接各点，拐角处磨圆。 */
function line(points: { x: number; y: number }[]): string {
  const p = points.filter((q, i) => i === 0 || q.x !== points[i - 1].x || q.y !== points[i - 1].y);
  let d = `M${p[0].x} ${p[0].y}`;
  for (const [i, at] of p.entries()) {
    const [from, to] = [p[i - 1], p[i + 1]];
    if (!from) continue;
    if (!to) {
      d += `L${at.x} ${at.y}`;
      continue;
    }
    const far = (q: typeof at) => Math.abs(q.x - at.x) + Math.abs(q.y - at.y);
    // 两个拐角离得近时各让一半。
    const r = Math.min(CORNER, far(from) / 2, far(to) / 2);
    const near = (q: typeof at) =>
      `${round(at.x + ((q.x - at.x) / far(q)) * r)} ${round(at.y + ((q.y - at.y) / far(q)) * r)}`;
    d += `L${near(from)}Q${at.x} ${at.y} ${near(to)}`;
  }
  return d;
}

const round = (n: number) => Math.round(n * 10) / 10;
