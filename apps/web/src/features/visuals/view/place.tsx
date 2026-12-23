// 子节点怎么放进 box、row、grid：各占多宽，怎么出现和消失。

import type { ReactNode } from "react";

import { cx } from "@/ui";

import { offsetOf, rowsOf, spanOf, tracks, type Tracks } from "./grid";
import { cellOf, GAP, named } from "./layout";
import { m, useAppear } from "./motion";
import { number, size, space, type ElementNode, type Props } from "./props";

/** 一个子节点，或者连续的文字和行内标签并成的一行。 */
export interface Piece {
  path: string;
  tag?: string;
  props: Props;
  /** 里面没有内容。 */
  empty?: boolean;
  content: ReactNode;
}

export function place(parent: ElementNode, pieces: Piece[]): ReactNode[] {
  if (parent.tag === "row") return inRow(pieces);
  const gap = space(parent.props.gap) ?? GAP[parent.tag];
  return pieces.map((p, i) => <Item key={p.path} {...p} gap={gap} first={i === 0} />);
}

/** 网格里的格子。用 `grid-row` 分行时，每行都从第一列开始，少写或多写一格不会影响其他行。 */
export function placeInGrid(grid: ElementNode, cut: (parent: ElementNode) => Piece[]): ReactNode[] {
  const { shares, fixed } = tracks(grid);
  const rows = rowsOf(grid);
  return (rows ?? [grid]).flatMap((line, i) => {
    let at = rows ? offsetOf(line, i, shares.length) : 0;
    return cut(line).map((p) => {
      const start = (at % shares.length) + 1;
      at += spanOf(p.props);
      return (
        <Cell
          key={p.path}
          {...p}
          shares={shares}
          fixed={fixed}
          start={start}
          row={rows ? i + 1 : undefined}
        />
      );
    });
  });
}

/** 居中的竖排里，这些只占内容那么宽，其余的（网格、图表、横排）撑满。 */
const SNUG = new Set(["box", "text", "title", "caption", "label", "badge", "icon", "button"]);

/** 竖排里的一项。 */
function Item({ tag, props, empty, content, gap, first }: Piece & { gap: number; first: boolean }) {
  const { animate, initial, exit } = useAppear(gap, first);
  const { share, px } = size(props.width) ?? {};
  const width = share === undefined ? px : `${share}%`;
  return (
    <m.div
      className={cx(
        "flex max-w-full min-w-0 flex-col",
        // 竖排时子元素默认撑满宽度，按钮例外：保持和文字一样宽，靠左放。
        tag === "button" && "items-start",
        tag === "spacer" && "flex-1",
        tag && !SNUG.has(tag) && "self-stretch",
      )}
      // 比例很小时也要放得下几个字；没有内容的色条照实际比例画。
      style={share === undefined || empty ? undefined : { minWidth: "min(100%, 96px)" }}
      initial={{ ...initial, width }}
      animate={{ ...animate, width }}
      exit={exit}
    >
      {content}
    </m.div>
  );
}

/** 网格里的一格，高度由整行决定，不展开。 */
function Cell({
  tag,
  props,
  content,
  shares,
  fixed,
  start,
  row,
}: Piece & Tracks & { start: number; row?: number }) {
  const small = { opacity: 0, scale: 0.97 };
  const span = spanOf(props);
  const full = props.span === "all" || span >= shares.length;
  // 行列对齐时，单独的文字和同一行的格子上下居中对齐；第一列是各行的名称，靠左。
  const label = fixed && (!tag || tag === "text" || tag === "caption" || tag === "title");
  const name = start === 1 && named(shares);
  // 大小不同的几块并排时，写了高度的一块保持自己的高度，不被同一行拉齐，否则看起来都一样大。
  const own = !fixed && size(props.height)?.px !== undefined;
  return (
    <m.div
      className={cx(
        "flex min-w-0 flex-col",
        label ? "justify-center" : !own && "*:grow",
        label && (name ? "text-left" : cellOf(shares.length) !== "aligned" && "text-center"),
        // 并排的数字之间用竖线隔开。
        tag === "stat" && "border-l border-line-strong pl-4",
      )}
      style={{
        gridRow: row,
        gridColumn: full ? "1 / -1" : `${row ? start : "auto"} / span ${span}`,
      }}
      initial={small}
      animate={{ opacity: 1, scale: 1 }}
      exit={small}
    >
      {content}
    </m.div>
  );
}

/**
 * 横排。写成百分比的宽度按除去固定宽度之后剩下的地方算，各行才能互相比较；不满 100% 时在末尾留空，后面的数字紧跟着色条。
 */
function inRow(pieces: Piece[]): ReactNode[] {
  const shares = pieces.map((p) => size(p.props.width)?.share);
  const stretches = pieces.some((p) => number(p.props.flex) !== undefined);
  const row = pieces.map<ReactNode>(({ path, props, empty, content }, i) => {
    const px = size(props.width)?.px;
    const grow = shares[i] ?? number(props.flex);
    if (px === undefined && grow === undefined) return content;
    return (
      <m.div
        key={path}
        className="flex min-w-0 flex-col *:grow"
        style={{
          ...(px === undefined ? { flexBasis: 0, flexShrink: 1 } : { width: px, flexShrink: 0 }),
          // 再窄也尽量让每行放得下两个字；手机上一行有好几块时让步，不然每块都一样宽，看不出占比。
          ...(!empty && { minWidth: `min(44px, ${Math.floor(40 / pieces.length)}%)` }),
        }}
        initial={false}
        animate={{ flexGrow: px === undefined ? grow : 0 }}
      >
        {content}
      </m.div>
    );
  });
  const rest = 100 - shares.reduce<number>((sum, n) => sum + (n ?? 0), 0);
  if (rest < 100 && rest > 0 && !stretches)
    row.push(<m.span key="rest" initial={false} animate={{ flexGrow: rest }} />);
  return row;
}
