import { createContext, use, useLayoutEffect, useRef, useState } from "react";

import { Table as UiTable, Td, Th, cx } from "@/ui";

import { m, Presence, useAppear, useEnter } from "./motion";
import { number, pick, text, type ViewProps } from "./props";

const Header = createContext(false);

/**
 * 有了表头和第一行就按内容定下列宽，之后不再变：后面的行还在输出，或者员工筛选数据时，各列都不会左右移动。
 */
export function Table({ node, props, children }: ViewProps) {
  const [first] = node.children;
  const columns = first && "tag" in first ? first.children.length : 0;
  const box = useRef<HTMLDivElement>(null);
  const [widths, setWidths] = useState<number[]>([]);
  const settled = widths.length === columns;
  const ready = node.children.length > 1;
  useLayoutEffect(() => {
    if (settled || !ready) return;
    const cells = [...(box.current?.querySelectorAll("tr:first-child > *") ?? [])];
    const actual = cells.map((c) => c.getBoundingClientRect().width);
    // 第一行可能恰好很短，给每列留个下限，后面长一些的内容才不会折成很多行。
    const least = (actual.reduce((a, b) => a + b, 0) / columns) * 0.6;
    if (least > 0) setWidths(actual.map((w) => Math.max(w, least)));
  }, [settled, ready, columns]);
  if (props.unfinished && !ready) return null;
  const total = widths.reduce((a, b) => a + b, 0);
  return (
    <div
      ref={box}
      className={cx(
        "overflow-hidden rounded-xl border border-line",
        settled && "[&_table]:table-fixed",
      )}
    >
      <UiTable minWidth={columns * 88}>
        {settled && (
          <colgroup>
            {widths.map((w, i) => (
              // oxlint-disable-next-line react/no-array-index-key -- 列没有别的标识
              <col key={i} style={{ width: `${(w / total) * 100}%` }} />
            ))}
          </colgroup>
        )}
        <tbody>
          <Presence>{children}</Presence>
        </tbody>
      </UiTable>
    </div>
  );
}

/** 表格行的高度由浏览器排，不能收起，只淡入淡出。 */
export const TableRow = ({ props, children }: ViewProps) => (
  <Header value={!!props.header}>
    <m.tr
      className={cx(
        "border-b border-line last:border-0",
        props.header ? "bg-bg" : "transition-colors hover:bg-bg",
      )}
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
    >
      {children}
    </m.tr>
  </Header>
);

const ALIGN: Record<string, string> = {
  end: "text-right! tabular-nums",
  right: "text-right! tabular-nums",
  center: "text-center!",
};

/** 突出一格，例如几个方案里最好的那个。 */
const EMPHASIS: Record<string, string> = {
  info: "bg-accent-soft font-medium text-accent",
  success: "bg-ok/8 font-medium text-ok",
  warning: "bg-warn/8 font-medium text-warn",
  danger: "bg-bad/8 font-medium text-bad",
};

export function TableCell({ props, children }: ViewProps) {
  const Cell = use(Header) ? Th : Td;
  return (
    <Cell
      className={cx(
        "py-2!",
        pick(ALIGN, props.align, ""),
        pick(EMPHASIS, props.tone ?? props.color, ""),
      )}
    >
      {children}
    </Cell>
  );
}

export function List({ props, children }: ViewProps) {
  const className = "space-y-1 pl-5 text-[15px] marker:text-faint";
  return props.marker === "number" ? (
    <ol className={cx("list-decimal", className)}>
      <Presence>{children}</Presence>
    </ol>
  ) : (
    <ul className={cx("list-disc", className)}>
      <Presence>{children}</Presence>
    </ul>
  );
}

export const ListItem = ({ children }: ViewProps) => <m.li {...useAppear()}>{children}</m.li>;

const FILL: Record<string, string> = {
  success: "bg-ok",
  warning: "bg-warn",
  danger: "bg-bad",
};

export function Progress({ props }: ViewProps) {
  const enter = useEnter();
  const max = number(props.max) ?? 100;
  const ratio = max > 0 ? Math.min(Math.max((number(props.value) ?? 0) / max, 0), 1) : 0;
  const percent = Math.round(ratio * 100);
  const label = text(props.label);
  return (
    <div>
      {(label || !!props.showValue) && (
        <div className="mb-1.5 flex justify-between gap-3 text-[13.5px] text-muted">
          <span>{label}</span>
          {!!props.showValue && <span className="text-fg tabular-nums">{percent}%</span>}
        </div>
      )}
      <div
        // oxlint-disable-next-line jsx-a11y/prefer-tag-over-role -- 原生 <progress> 的样式各浏览器写法不同，做不出一致的外观
        role="progressbar"
        aria-label={label ?? "进度"}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent}
        className="h-1.5 overflow-hidden rounded-full bg-hover"
      >
        <m.div
          className={cx("h-full rounded-full", pick(FILL, props.color, "bg-accent"))}
          initial={{ width: "0%" }}
          animate={{ width: `${percent}%` }}
          transition={enter()}
        />
      </div>
    </div>
  );
}
