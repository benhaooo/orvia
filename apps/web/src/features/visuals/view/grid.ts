// 网格怎么分行分列。只读属性和子节点，不涉及画法。

import type { UiNode } from "../types";
import { number, text, type ElementNode } from "./props";

const MAX_COLUMNS = 53;

export interface Tracks {
  /** 各列宽度的比例。 */
  shares: number[];
  /** 行和列要对齐，窄屏也不减少列数。 */
  fixed: boolean;
}

const isRow = (n: UiNode): n is ElementNode => "tag" in n && n.tag === "grid-row";
export const spanOf = (props: Record<string, unknown>) => Math.max(number(props.span) ?? 1, 1);

/** 用 `grid-row` 分行时的各行，单独写在外面的内容自成一行；没有分行时为 null，格子按列数依次往下排。 */
export function rowsOf(grid: ElementNode): ElementNode[] | null {
  if (!grid.children.some(isRow)) return null;
  return grid.children.map((n) =>
    isRow(n) ? n : { path: n.path, tag: "grid-row", props: {}, on: [], children: [n] },
  );
}

const isEmpty = (n: UiNode | undefined) =>
  !!n && "tag" in n && n.children.length === 0 && !n.props.background;

const width = (row: ElementNode) =>
  row.children.reduce((sum, n) => sum + ("tag" in n ? spanOf(n.props) : 1), 0);

/** `columns` 写成 `[1.5,1,1]` 或 `"1.5fr 1fr 1fr"` 时，各列宽度的比例。 */
function ratios(columns: unknown): number[] | null {
  if (columns === undefined || number(columns) !== undefined) return null;
  const parts = Array.isArray(columns)
    ? columns
    : (text(columns) ?? "")
        .replace(/repeat\((\d+),([^)]*)\)/g, (_, n: string, part: string) =>
          `${part} `.repeat(Math.min(Number(n), MAX_COLUMNS)),
        )
        .trim()
        .split(/\s+/);
  // 按像素写的列和按比例写的混在一起时，把 100 像素当作一份。
  return parts.slice(0, MAX_COLUMNS).map((part) => {
    const n = Number.parseFloat(text(part) ?? "") || 1;
    return n >= 20 ? n / 100 : n;
  });
}

export function tracks(grid: ElementNode): Tracks {
  const { columns } = grid.props;
  const rows = rowsOf(grid);
  const list = ratios(columns);
  const written = list?.length ?? Math.round(number(columns) ?? (rows ? 1 : 2));
  // 有一行写得比列数多时以它为准，多出来的格子才不会挤到下一行。
  const count = Math.min(Math.max(written, ...(rows ?? []).map(width), 1), MAX_COLUMNS);
  const shares = Array.from({ length: count }, (_, i) => list?.[i] ?? 1);
  // 左上角空着，说明第一列是各行的名称；没有单独写宽度时比别的列宽一些。
  if (rows && isEmpty(rows[0]?.children[0]) && shares.every((n) => n === shares[0]))
    shares[0] *= 1.4;
  return {
    shares,
    fixed: !!rows || !!list || count > 6 || grid.children.some((n) => "tag" in n && !!n.props.span),
  };
}

/** 表头漏写了左上角的空格时，整行往右让一格，才能和下面的内容对上。 */
export const offsetOf = (row: ElementNode, index: number, count: number) =>
  index === 0 && count > 2 && width(row) === count - 1 ? 1 : 0;
