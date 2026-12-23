import { useState } from "react";

import { HALO } from "../frame";
import { textWidth } from "../measure";
import { enter, m, timed } from "../motion";
import { Bars, Figure, Line, type Position } from "./marks";
import { compact, ticks, type ChartModel } from "./model";
import { Tip } from "./Tip";

export const HEIGHT = 232;
const BOTTOM = 28;
/** 右侧写数值的地方，最多占这么宽；再长就不写了，看悬停提示。 */
const SIDE = 0.24;

/** 柱状图和折线图。width 是实测的像素宽度，这样文字和线条不会被拉伸。 */
export function Cartesian({
  model,
  width,
  focus,
}: {
  model: ChartModel;
  width: number;
  /** 图例上指着的系列。 */
  focus: number | null;
}) {
  const [active, setActive] = useState<number | null>(null);
  const { rows, series, type, target } = model;
  const last = rows.length - 1;

  const ends = type === "line" && series.length <= 4 ? series : [];
  const side = [
    ...(target ? [textWidth(target.label, 12)] : []),
    ...ends.map((s, k) =>
      textWidth(rows[last].values[k] === null ? "" : s.format(rows[last].values[k]), 12),
    ),
  ].filter((w) => w <= width * SIDE);
  const right = side.length > 0 ? Math.max(...side) + 12 : 8;

  const aside = !!target && textWidth(target.label, 12) + 12 <= right;

  // 只有一个系列、每根柱子上都写得下数值时，刻度和网格线是重复的，不画。
  const labelled =
    type === "bar" &&
    series.length === 1 &&
    rows.every(
      ({ values: [v] }) =>
        v === null || textWidth(series[0].format(v), 12.5) + 6 < (width - right) / rows.length,
    );
  const known = [...rows.flatMap((r) => r.values), target?.value ?? null];
  const scale = ticks(known);
  const [low, high] = labelled ? range(known) : [scale[0], scale.at(-1)!];
  // 标注写在数据点上方，要多留一行。
  const top = rows.some((r) => r.note) ? 44 : 22;
  const base = HEIGHT - BOTTOM;
  const left = labelled
    ? 0
    : Math.ceil(Math.max(...scale.map((t) => textWidth(compact(t), 11)))) + 12;
  const plot = Math.max(width - left - right, 40);
  const band = plot / rows.length;
  const at: Position = {
    x: (i) => left + band * (i + 0.5),
    y: (v) => base - ((v - low) / (high - low)) * (base - top),
  };
  const stride = Math.ceil((Math.max(...rows.map((r) => textWidth(r.name, 12))) + 10) / band);
  const shown = active !== null && active <= last ? active : null;

  // 右侧的数字按高低依次放，会重叠的不写。
  const taken = target ? [at.y(target.value)] : [];
  const values = ends
    .flatMap((s, k) => {
      const v = rows[last].values[k];
      return v === null ? [] : [{ k, y: at.y(v), label: s.format(v) }];
    })
    .filter(({ y, label }) => {
      if (textWidth(label, 12) > right || taken.some((t) => Math.abs(t - y) < 14)) return false;
      taken.push(y);
      return true;
    });

  return (
    <div className="relative">
      <svg
        width={width}
        height={HEIGHT}
        className="overflow-visible"
        role="img"
        aria-label={`${series.map((s) => s.label).join("、")}，共 ${rows.length} 项`}
        onPointerMove={(e) => {
          const from = e.clientX - e.currentTarget.getBoundingClientRect().left - left;
          setActive(Math.min(Math.max(Math.floor(from / band), 0), last));
        }}
        onPointerLeave={() => setActive(null)}
      >
        {/* 透明的底，鼠标在两根柱子之间也算指着。 */}
        <rect width={width} height={HEIGHT} fill="transparent" />
        {!labelled &&
          scale.map((t) => (
            <g key={t}>
              <line x1={left} x2={left + plot} y1={at.y(t)} y2={at.y(t)} stroke="var(--line)" />
              <text
                x={left - 10}
                y={at.y(t)}
                textAnchor="end"
                dominantBaseline="middle"
                className="fill-faint text-[11px] tabular-nums"
              >
                {compact(t)}
              </text>
            </g>
          ))}
        <line x1={left} x2={left + plot} y1={at.y(0)} y2={at.y(0)} stroke="var(--line-strong)" />
        {rows.map((r, i) =>
          i % stride === 0 ? (
            <text
              // oxlint-disable-next-line react/no-array-index-key -- 名称可能重复，行没有别的标识
              key={i}
              x={at.x(i)}
              y={HEIGHT - 7}
              textAnchor="middle"
              className={`text-[12px] ${i === shown ? "fill-fg" : "fill-muted"}`}
            >
              {r.name}
            </text>
          ) : null,
        )}
        {target && (
          <m.g initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={enter()}>
            <line
              x1={left}
              x2={left + plot}
              y1={at.y(target.value)}
              y2={at.y(target.value)}
              stroke="var(--muted)"
              strokeDasharray="3 4"
            />
            <text
              x={left + plot + (aside ? 8 : 0)}
              y={at.y(target.value) - (aside ? 0 : 9)}
              textAnchor={aside ? "start" : "end"}
              dominantBaseline="middle"
              className="fill-muted text-[12px]"
              {...HALO}
            >
              {target.label}
            </text>
          </m.g>
        )}
        {type === "bar" ? (
          <Bars
            model={model}
            band={band}
            at={at}
            labelled={labelled}
            active={shown}
            focus={focus}
          />
        ) : (
          <>
            {shown !== null && (
              <line
                x1={at.x(shown)}
                x2={at.x(shown)}
                y1={top}
                y2={base}
                stroke="var(--line-strong)"
              />
            )}
            {series.map((s, k) => (
              <Line key={s.key} model={model} index={k} at={at} active={shown} focus={focus} />
            ))}
            {values.map((v) => (
              <Figure
                key={v.k}
                x={at.x(last) + 10}
                y={v.y}
                dominantBaseline="middle"
                className="fill-fg text-[12px] font-medium tabular-nums"
                transition={timed({ opacity: enter(0, 0.5, 0.3) })}
              >
                {v.label}
              </Figure>
            ))}
          </>
        )}
        {rows.map((r, i) => {
          if (!r.note) return null;
          // 单系列的柱子上方还有数值，标注再往上放一点。
          const gap = labelled ? 23 : 9;
          const from = at.y(Math.max(0, ...r.values.map((v) => v ?? 0))) - gap;
          const half = textWidth(r.note, 12) / 2;
          const middle = Math.min(Math.max(at.x(i), left + half), width - half);
          return (
            <m.g
              key={r.name}
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              transition={enter(0, 0.4, 0.35)}
            >
              <line x1={at.x(i)} x2={at.x(i)} y1={from} y2={from - 6} stroke="var(--faint)" />
              <text
                x={middle}
                y={from - 11}
                textAnchor="middle"
                className="fill-fg text-[12px] font-medium"
                {...HALO}
              >
                {r.note}
              </text>
            </m.g>
          );
        })}
      </svg>
      {/* 柱子上已经写着数值时，不用再弹出同样的内容。 */}
      {shown !== null && !labelled && (
        <Tip model={model} row={shown} x={at.x(shown)} width={width} />
      )}
    </div>
  );
}

function range(values: (number | null)[]): [number, number] {
  const known = values.filter((v) => v !== null);
  const [low, high] = [Math.min(0, ...known), Math.max(0, ...known)];
  // 全是 0 时上下界也不能重合，否则算坐标会除以 0。
  return low === high ? [0, 1] : [low, high];
}
