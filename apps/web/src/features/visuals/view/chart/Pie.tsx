import { useState } from "react";

import { fade, m, useEnter, timed } from "../motion";
import { slices, type ChartModel } from "./model";

const R = 62;
const THICK = 17;
/** 相邻两块之间的空隙，占整圈的比例，大约 2.5px。 */
const GAP = 0.0065;

/** 圆环图。中间写出指着的那一块，平时写最大的一块。 */
export function Pie({ model }: { model: ChartModel }) {
  const [active, setActive] = useState<number | null>(null);
  const enter = useEnter();
  const [series] = model.series;
  const list = slices(model);
  if (list.length === 0) return null;
  // 每块的起点是前面各块之和。
  const starts = list.map((_, i) => list.slice(0, i).reduce((sum, s) => sum + s.share, 0));
  const at = active !== null && active < list.length ? active : null;
  const shown = list[at ?? list.reduce((best, s, i) => (s.share > list[best].share ? i : best), 0)];
  const gap = list.length > 1 ? GAP : 0;

  return (
    <div className="flex flex-wrap items-center gap-x-8 gap-y-4">
      <div className="relative h-40 w-40 shrink-0">
        <svg
          viewBox="-80 -80 160 160"
          className="h-full w-full"
          role="img"
          aria-label={series.label}
          onPointerMove={(e) => {
            const box = e.currentTarget.getBoundingClientRect();
            const [x, y] = [e.clientX - box.x - box.width / 2, e.clientY - box.y - box.height / 2];
            const turn = (Math.atan2(y, x) / (2 * Math.PI) + 1.25) % 1;
            setActive(starts.findLastIndex((s) => s <= turn));
          }}
          onPointerLeave={() => setActive(null)}
        >
          <g transform="rotate(-90)">
            {list.map((s, i) => (
              <m.circle
                key={s.name + s.color}
                r={R}
                fill="none"
                stroke={s.color}
                // 每块从自己的起点展开。两段加起来超过一整圈，不会从头再画一段。
                initial={{ pathLength: 0, pathSpacing: 2, pathOffset: starts[i] + gap / 2 }}
                animate={{
                  ...fade(at !== null && at !== i),
                  pathLength: Math.max(s.share - gap, 0.004),
                  pathSpacing: 2,
                  pathOffset: starts[i] + gap / 2,
                  strokeWidth: i === at ? THICK + 5 : THICK,
                }}
                transition={timed({ pathLength: enter(0, 0, 0.7) })}
              />
            ))}
          </g>
        </svg>
        <div className="pointer-events-none absolute inset-0 grid place-content-center text-center">
          <span className="text-[24px] leading-tight font-semibold tracking-tight tabular-nums">
            {percent(shown.share)}
          </span>
          <span className="mx-auto max-w-[88px] truncate text-[12px] text-muted">{shown.name}</span>
        </div>
      </div>
      <ul className="min-w-56 flex-1 text-[13px]" onPointerLeave={() => setActive(null)}>
        {list.map((s, i) => (
          <m.li
            key={s.name + s.color}
            className="flex items-center gap-2.5 border-b border-line py-[7px] last:border-0"
            initial={false}
            animate={fade(at !== null && at !== i, 0.4)}
            onPointerMove={() => setActive(i)}
          >
            <span className="h-2 w-2 shrink-0 rounded-full" style={{ background: s.color }} />
            <span className="min-w-0 flex-1 truncate">{s.name}</span>
            <span className="font-medium tabular-nums">{series.format(s.value)}</span>
            <span className="w-10 text-right text-muted tabular-nums">{percent(s.share)}</span>
          </m.li>
        ))}
      </ul>
    </div>
  );
}

const percent = (share: number) => `${Math.round(share * 100)}%`;
