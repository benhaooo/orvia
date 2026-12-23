import { m } from "../motion";
import type { ChartModel } from "./model";

const WIDTH = 200;

/** 悬停提示：指着的那一项的全部数值。换到旁边一项时滑过去，不闪烁。 */
export function Tip({
  model,
  row,
  x,
  width,
}: {
  model: ChartModel;
  row: number;
  x: number;
  width: number;
}) {
  const { name, values } = model.rows[row];
  // 右边放不下时放到左边。
  const side =
    x + WIDTH + 14 > width ? { x: "-100%", marginLeft: -14 } : { x: "0%", marginLeft: 14 };
  return (
    <m.div
      className="pointer-events-none absolute top-0 left-0"
      initial={{ opacity: 0, x }}
      animate={{ opacity: 1, x }}
    >
      <m.div
        className="w-max rounded-xl border border-line bg-panel px-3 py-2 text-[12.5px] shadow-float"
        style={{ maxWidth: WIDTH }}
        initial={side}
        animate={side}
      >
        <p className="text-[12px] text-muted">{name}</p>
        {model.series.map((s, k) => (
          <p key={s.key} className="mt-1 flex items-center gap-2">
            <span className="h-2 w-2 shrink-0 rounded-full" style={{ background: s.color }} />
            <span className="min-w-0 flex-1 truncate text-muted">{s.label}</span>
            <span className="ml-2 font-semibold tabular-nums">
              {values[k] === null ? "—" : s.format(values[k])}
            </span>
          </p>
        ))}
      </m.div>
    </m.div>
  );
}
