import { useState } from "react";

import { fade, m, useEnter, useRolling } from "../motion";
import type { ChartModel } from "./model";

/** 横向条形图：名称和数值都直接写出来，不需要坐标轴。 */
export function HorizontalBars({ model, focus }: { model: ChartModel; focus: number | null }) {
  const { rows, series } = model;
  const [active, setActive] = useState<number | null>(null);
  const enter = useEnter();
  const max = Math.max(...rows.flatMap((r) => r.values.map((v) => Math.abs(v ?? 0)))) || 1;
  return (
    <div
      className="grid grid-cols-[fit-content(40%)_1fr] items-center text-[13px]"
      onPointerLeave={() => setActive(null)}
    >
      {rows.map((r, i) => {
        const dim = fade(active !== null && active !== i);
        return (
          // oxlint-disable-next-line react/no-array-index-key -- 名称可能重复，行没有别的标识
          <div key={i} className="contents" onPointerMove={() => setActive(i)}>
            <m.span className="py-[5px] pr-4" initial={false} animate={dim}>
              {r.name}
            </m.span>
            <m.div className="space-y-0.5 py-[5px]" initial={false} animate={dim}>
              {series.map((s, k) => (
                <m.div
                  key={s.key}
                  className="flex items-center gap-2.5"
                  initial={false}
                  animate={fade(focus !== null && focus !== k, 0.25)}
                >
                  {/* 留出数值的位置，最长的条也不会把数字挤到外面。标注放不下时截断，不能把条挤短。 */}
                  <m.span
                    className="h-3.5 w-[calc((100%-80px)*var(--part))] min-w-0.5 shrink-0 rounded-r-[5px]"
                    style={{ background: s.color }}
                    initial={{ "--part": 0 }}
                    animate={{ "--part": Math.abs(r.values[k] ?? 0) / max }}
                    transition={enter(i)}
                  />
                  <Value>{r.values[k] === null ? "—" : s.format(r.values[k])}</Value>
                  {k === 0 && r.note && (
                    <span className="min-w-0 truncate text-muted">{r.note}</span>
                  )}
                </m.div>
              ))}
            </m.div>
          </div>
        );
      })}
    </div>
  );
}

const Value = ({ children }: { children: string }) => (
  <m.span className="font-medium whitespace-nowrap tabular-nums">{useRolling(children)}</m.span>
);
