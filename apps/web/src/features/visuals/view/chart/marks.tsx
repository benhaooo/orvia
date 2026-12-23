import { useId, type ComponentProps } from "react";

import { cx } from "@/ui";

import { HALO } from "../frame";
import { draw, enter, fade, m, useEnter, useRolling, timed } from "../motion";
import type { ChartModel } from "./model";

interface Point {
  x: number;
  y: number;
}

export interface Position {
  x: (i: number) => number;
  y: (v: number) => number;
}

const GAP = 2;

export function Bars({
  model: { rows, series },
  band,
  at,
  labelled,
  active,
  focus,
}: {
  model: ChartModel;
  band: number;
  at: Position;
  labelled: boolean;
  active: number | null;
  focus: number | null;
}) {
  const slot = Math.min((band * 0.72) / series.length, (series.length === 1 ? 32 : 22) + GAP);
  const bar = Math.max(slot - GAP, 1);
  const base = at.y(0);
  const tint = useId();
  const bars = rows.map((r, i) => (
    <g
      // oxlint-disable-next-line react/no-array-index-key -- 名称可能重复，行没有别的标识
      key={i}
    >
      {r.values.map((v, k) => {
        if (v === null) return null;
        const from = at.x(i) - (slot * series.length) / 2 + slot * k + GAP / 2;
        const d = column(from, base, at.y(v), bar);
        return (
          <m.path
            key={series[k].key}
            fill={`url(#${tint}${k})`}
            // 从基线长出来：正数往上，负数往下。
            style={{ originY: v < 0 ? 0 : 1 }}
            initial={{ d, scaleY: 0 }}
            animate={{
              ...fade((active !== null && active !== i) || (focus !== null && focus !== k)),
              d,
              scaleY: 1,
            }}
            transition={timed({ scaleY: enter(i + k) })}
          />
        );
      })}
      {labelled && r.values[0] !== null && (
        <Figure
          x={at.x(i)}
          y={at.y(r.values[0]) + (r.values[0] < 0 ? 16 : -8)}
          textAnchor="middle"
          // 只换颜色，不变透明：文字后面可能是目标线。
          className={cx(
            "text-[12.5px] font-medium tabular-nums",
            active !== null && active !== i ? "fill-faint" : "fill-fg",
          )}
          transition={timed({ opacity: enter(i, 0.3, 0.3) })}
        >
          {series[0].format(r.values[0])}
        </Figure>
      )}
    </g>
  ));
  return (
    <>
      {/* 靠近基线的一端略浅，大片纯色就不会显得沉。 */}
      {series.map((s, k) => (
        <linearGradient key={s.key} id={`${tint}${k}`} x1="0" x2="0" y1="0" y2="1">
          <stop offset="0" stopColor={s.color} />
          <stop offset="1" stopColor={s.color} stopOpacity="0.72" />
        </linearGradient>
      ))}
      {bars}
    </>
  );
}

/** 写在图上的数值，跟着数据一起移动。 */
export const Figure = ({
  x,
  y,
  children,
  ...rest
}: Omit<ComponentProps<typeof m.text>, "children"> & {
  x: number;
  y: number;
  children: string;
}) => (
  <m.text
    initial={{ opacity: 0, attrX: x, attrY: y }}
    animate={{ opacity: 1, attrX: x, attrY: y }}
    {...HALO}
    {...rest}
  >
    <m.tspan>{useRolling(children)}</m.tspan>
  </m.text>
);

/** 从基线长出来的柱子：数据一端是圆角，基线一端是直角。 */
function column(left: number, base: number, end: number, width: number) {
  const r = Math.min(6, width / 2.5, Math.abs(end - base));
  const inner = end + Math.sign(base - end) * r;
  return `M${left} ${base}V${inner}Q${left} ${end} ${left + r} ${end}H${left + width - r}Q${left + width} ${end} ${left + width} ${inner}V${base}Z`;
}

export function Line({
  model: { rows, series },
  index,
  at,
  active,
  focus,
}: {
  model: ChartModel;
  index: number;
  at: Position;
  active: number | null;
  focus: number | null;
}) {
  const tint = useId();
  const first = useEnter();
  const { color } = series[index];
  const base = at.y(0);
  const points = rows.map((r, i): Point | null => {
    const v = r.values[index];
    return v === null ? null : { x: at.x(i), y: at.y(v) };
  });
  const runs = split(points);
  const pen = draw(index * 3, 0, 0.7);
  const line = runs.map(path).join("");
  const area = runs
    .map((run) => `${path(run)}L${run.at(-1)!.x} ${base}L${run[0].x} ${base}Z`)
    .join("");
  const last = points.findLastIndex((p) => p);
  const dots = points.flatMap((p, i) => {
    if (!p) return [];
    // 末尾、有标注的、前后都缺数据的点一直显示，其余的指到才显示。
    const always = i === last || !!rows[i].note || (!points[i - 1] && !points[i + 1]);
    return always || i === active ? [{ ...p, i }] : [];
  });
  return (
    <m.g stroke={color} initial={false} animate={fade(focus !== null && focus !== index, 0.2)}>
      {series.length === 1 && (
        <>
          <linearGradient id={tint} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor={color} stopOpacity="0.22" />
            <stop offset="1" stopColor={color} stopOpacity="0" />
          </linearGradient>
          <m.path
            fill={`url(#${tint})`}
            stroke="none"
            initial={{ d: area, opacity: 0 }}
            animate={{ d: area, opacity: 1 }}
            transition={timed({ opacity: enter(0, 0.35, 0.4) })}
          />
        </>
      )}
      <m.path
        fill="none"
        strokeWidth={2.25}
        strokeLinejoin="round"
        strokeLinecap="round"
        initial={{ ...pen.initial, d: line }}
        animate={{ ...pen.animate, d: line }}
        transition={pen.transition}
      />
      {dots.map((p) => (
        <m.circle
          key={p.i}
          fill={color}
          stroke="var(--surface)"
          strokeWidth={2}
          initial={{ cx: p.x, cy: p.y, r: 0 }}
          animate={{ cx: p.x, cy: p.y, r: p.i === active ? 5 : 4 }}
          transition={timed({ r: first(index * 3, 0.5, 0.3) })}
        />
      ))}
    </m.g>
  );
}

/** 用直线连，不画成平滑的曲线：「超过 100% 才有提成」这样的折点本身就是要让人看到的内容。 */
const path = (run: Point[]) => run.map((p, i) => `${i ? "L" : "M"}${p.x} ${p.y}`).join("");

/** 缺数据的地方断开，不连成一条假的线。 */
function split(points: (Point | null)[]): Point[][] {
  const runs: Point[][] = [];
  for (const [i, p] of points.entries()) {
    if (!p) continue;
    if (points[i - 1]) runs.at(-1)!.push(p);
    else runs.push([p]);
  }
  return runs;
}
