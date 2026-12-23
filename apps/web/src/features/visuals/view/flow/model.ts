import { list, pick, record, text, type Props } from "../props";

export type Tone = "info" | "success" | "warning" | "danger";
export type Direction = "right" | "down";

export interface FlowNode {
  id: string;
  label: string;
  note?: string;
  /** 并列的几项，在节点里画成小方块。 */
  items: string[];
  tone?: Tone;
  /** 需要判断的一步，画成圆头。 */
  decision: boolean;
}

export interface FlowEdge {
  from: string;
  to: string;
  label?: string;
  dashed: boolean;
  /** 关系没有方向时不画箭头。 */
  arrow: boolean;
}

export interface FlowModel {
  nodes: FlowNode[];
  edges: FlowEdge[];
  /** 没写时按宽度自动选。 */
  direction?: Direction;
}

const MAX_NODES = 40;
const TONES: Record<string, Tone> = {
  info: "info",
  success: "success",
  warning: "warning",
  danger: "danger",
};
const DIRECTIONS: Record<string, Direction> = { right: "right", down: "down" };

/** 读取 `<flow nodes edges/>`；没有节点时返回 null。 */
export function flowModel(props: Props): FlowModel | null {
  const nodes = new Map<string, FlowNode>();
  const add = (id: string, spec: Props = {}) =>
    nodes.set(id, {
      id,
      label: text(spec.label) ?? id,
      note: text(spec.note),
      items: list(spec.items).flatMap((v) => text(v) ?? text(record(v).label) ?? []),
      tone: pick<Tone | undefined>(TONES, spec.tone, undefined),
      decision: !!spec.decision,
    });
  for (const n of list(props.nodes)) {
    const spec = record(n);
    const id = text(n) ?? text(spec.id) ?? text(spec.label);
    if (id !== undefined && nodes.size < MAX_NODES) add(id, spec);
  }
  const edges = list(props.edges).flatMap((e): FlowEdge[] => {
    const spec = Array.isArray(e) ? { from: e[0], to: e[1], label: e[2] } : record(e);
    const from = text(spec.from);
    const to = text(spec.to);
    if (from === undefined || to === undefined) return [];
    // 连线用到了没列出来的节点，直接用它的名字补上。
    for (const id of [from, to]) if (!nodes.has(id) && nodes.size < MAX_NODES) add(id);
    if (!nodes.has(from) || !nodes.has(to)) return [];
    const { dashed, arrow } = record(e);
    return [{ from, to, label: text(spec.label), dashed: !!dashed, arrow: arrow !== false }];
  });
  if (nodes.size === 0) return null;
  const direction = pick<Direction | undefined>(DIRECTIONS, props.direction, undefined);
  return { nodes: [...nodes.values()], edges, direction };
}
