import { createContext, use } from "react";

import { cx, Tooltip } from "@/ui";

import type { UiNode } from "../types";
import { tracks } from "./grid";
import { Presence } from "./motion";
import { pick, size, space, text, type ElementNode, type ViewProps } from "./props";
import { isTile, surface } from "./surface";

/** 子节点之间默认的间距。 */
export const GAP: Record<string, number> = {
  box: 12,
  column: 12,
  "grid-item": 12,
  grid: 12,
  card: 8,
};

const ROW_ALIGN: Record<string, string> = {
  start: "items-start",
  center: "items-center",
  end: "items-end",
  baseline: "items-baseline",
  stretch: "items-stretch",
};
const ALIGN: Record<string, string> = {
  ...ROW_ALIGN,
  center: "items-center text-center",
  end: "items-end text-right",
};
const JUSTIFY: Record<string, string> = {
  start: "justify-start",
  center: "justify-center",
  end: "justify-end",
  between: "justify-between",
  "space-between": "justify-between",
};

/** 在哪种格子里：没有对齐要求、和别的格子排成一行、密集（文字居中、字号小一号）、只够放一块颜色。 */
export type Cell = "free" | "aligned" | "dense" | "tiny";
const InCell = createContext<Cell>("free");
/** 外面一层是居中的竖排。 */
const Centered = createContext(false);

/** 行列对齐的网格，列越多格子越小。 */
export const cellOf = (columns: number): Cell =>
  columns > 12 ? "tiny" : columns > 4 ? "dense" : "aligned";

/** 只有颜色的格子没有内容撑开，要另外给高度才看得见；格子很小时画成方块。 */
const DOT = { aspectRatio: 1, maxHeight: 28 };

/** 标题也可以写成属性：`<card title="工作日">`。 */
const Heading = ({ props }: Pick<ViewProps, "props">) =>
  text(props.title) && <div className="font-medium">{text(props.title)}</div>;

export function Box({ node, props, children }: ViewProps) {
  const cell = use(InCell);
  const small = cell === "dense" || cell === "tiny";
  const tile = isTile(props);
  const { className, style } = surface(
    props,
    tile && small ? { padding: 6, radius: cell === "tiny" ? 3 : 6 } : undefined,
  );
  const empty = tile && node.children.length === 0;
  // 格子里只有一个词或一个数时放在正中间，有几项内容时按平常的方式排。
  const centered = small || (cell === "aligned" && node.children.every((n) => "text" in n));
  const align = text(props.align) ?? (centered ? "center" : "");
  const justify = text(props.justify) ?? (centered || props.height ? align : "");
  const box = (
    <div
      className={cx(
        "flex min-w-0 flex-col",
        className,
        pick(ALIGN, align, ""),
        pick(JUSTIFY, justify, ""),
        small && "text-[13px] leading-snug",
      )}
      style={{
        gap: space(props.gap) ?? (small ? 2 : GAP.box),
        ...style,
        ...(empty && { padding: 0, ...(cell === "tiny" ? DOT : { minHeight: 28 }) }),
        ...(style.minHeight !== undefined && { minHeight: style.minHeight }),
      }}
    >
      <InCell value="free">
        <Centered value={align === "center"}>
          <Heading props={props} />
          <Presence>{children}</Presence>
        </Centered>
      </InCell>
    </div>
  );
  return <Tooltip content={text(props.hint)}>{box}</Tooltip>;
}

/** 横排里没有内容的小块是图例。面积小，底色要深一些才认得出是什么颜色。 */
export const isSwatch = (n: ElementNode) =>
  n.tag === "box" && n.children.length === 0 && (size(n.props.width ?? 12)?.px ?? 99) <= 24;

export const Swatch = ({ props }: Pick<ViewProps, "props">) => {
  const { className, style } = surface({ heat: 0.6, border: props.border, ...props });
  return (
    <span
      className={cx("inline-block h-3 w-3 shrink-0", className)}
      style={{ ...style, padding: 0, minHeight: 0, borderRadius: 4 }}
    />
  );
};

const BLOCKS = new Set(["box", "column", "row", "card"]);
/** 有内容、有底色或边框的一块。 */
const isBlock = (n: UiNode) =>
  "tag" in n && BLOCKS.has(n.tag) && n.children.length > 0 && (n.tag === "card" || isTile(n.props));

export function Row({ node, props, children }: ViewProps) {
  const { className, style } = surface(props);
  const centered = use(Centered);
  // 按比例分宽度的几项要排在同一行，不能换行。
  const shared = node.children.some((n) => "tag" in n && size(n.props.width)?.share !== undefined);
  return (
    <div
      className={cx(
        // 滑块和输入框没有自己的宽度，不撑开就只剩标题那么窄。
        "flex min-w-0 has-[>[data-field]]:items-end *:data-[field=grow]:flex-[1_1_160px]",
        !shared && "flex-wrap",
        className,
        // 几块并排时一样高。
        pick(
          ROW_ALIGN,
          props.align,
          node.children.filter(isBlock).length > 1 ? "" : "items-center",
        ),
        pick(JUSTIFY, props.justify, centered ? JUSTIFY.center : ""),
      )}
      style={{ gap: space(props.gap) ?? 8, ...style }}
    >
      <InCell value="aligned">
        <Centered value={false}>{children}</Centered>
      </InCell>
    </div>
  );
}

/** 第一列写得比第二列宽，放的是各行的名称。 */
export const named = ([name, first]: number[]) => name > first;

/** 名称通常只有几个字，宽度到够用为止，剩下的留给内容。 */
function nameColumn(shares: number[]): string {
  const part = shares[0] / shares.reduce((sum, n) => sum + n, 0);
  return `min(${part * 100}%, ${(shares[0] / shares[1]) * 80}px)`;
}

export function Grid({ node, props, children }: ViewProps) {
  const { shares, fixed } = tracks(node);
  if (fixed) {
    const cell = cellOf(shares.length);
    // 每列至少这么宽，再放不下就左右滚动。列很多时格子里没有文字，或者几列合成一格，可以更窄。
    const least = cell === "aligned" ? 0 : shares.length > 24 ? 4 : 14;
    return (
      <div className={cx(cell !== "aligned" && "overflow-x-auto")}>
        <div
          className={cx("grid", cell !== "aligned" && "text-center text-[13px] leading-snug")}
          style={{
            gap: space(props.gap) ?? { free: 8, aligned: 8, dense: 4, tiny: 3 }[cell],
            gridTemplateColumns: shares
              .map((n, i) =>
                i === 0 && named(shares) ? nameColumn(shares) : `minmax(${least}px, ${n}fr)`,
              )
              .join(" "),
          }}
        >
          <InCell value={cell}>
            <Presence>{children}</Presence>
          </InCell>
        </div>
      </div>
    );
  }
  const gap = space(props.gap) ?? GAP.grid;
  const columns = shares.length;
  // 每列至少 130px，窄屏放不下时自动减少列数。
  const width = `max(130px, (100% - ${(columns - 1) * gap}px) / ${columns})`;
  return (
    <div
      className="grid"
      style={{ gap, gridTemplateColumns: `repeat(auto-fill, minmax(min(100%, ${width}), 1fr))` }}
    >
      <Presence>{children}</Presence>
    </div>
  );
}

export function Card({ props, children }: ViewProps) {
  const { className, style } = surface(props, { padding: 16, radius: 12 });
  return (
    <div
      className={cx(
        "framed flex min-w-0 flex-col",
        className,
        !style.background && "bg-bg [--surface:var(--bg)]",
      )}
      style={{ gap: space(props.gap) ?? GAP.card, ...style }}
    >
      <InCell value="free">
        <Heading props={props} />
        <Presence>{children}</Presence>
      </InCell>
    </div>
  );
}

export const Divider = () => <hr className="border-line" />;
export const Spacer = () => <span className="flex-1" />;
