import { m, pulse } from "../motion";
import { HEIGHT } from "./Cartesian";
import type { ChartModel } from "./model";

const SHAPE = [0.42, 0.64, 0.5, 0.82, 0.7, 0.94];

/** 数据还没写完时的灰色轮廓。只表示这里会有一张什么样的图，不带数字和刻度，免得被当成真的数据。 */
export function Outline({ model }: { model: ChartModel }) {
  if (model.type === "pie")
    return (
      <m.div {...pulse()} className="h-40 w-40 p-[9px]">
        <div className="h-full w-full rounded-full border-17 border-hover" />
      </m.div>
    );
  if (model.type === "line")
    return (
      <m.svg
        {...pulse()}
        viewBox="0 0 100 100"
        preserveAspectRatio="none"
        className="w-full"
        style={{ height: HEIGHT }}
        aria-hidden="true"
      >
        <path
          d="M2 72L18 60L34 66L50 46L66 50L82 28L98 18"
          fill="none"
          stroke="var(--hover)"
          strokeWidth={6}
          strokeLinecap="round"
          strokeLinejoin="round"
          vectorEffect="non-scaling-stroke"
        />
      </m.svg>
    );
  if (model.horizontal)
    return (
      <div className="space-y-3 py-[5px]">
        {SHAPE.slice(1).map((part, i) => (
          <m.div
            key={part}
            {...pulse(i)}
            className="h-3.5 rounded-[5px] bg-hover"
            style={{ width: `${part * 100}%` }}
          />
        ))}
      </div>
    );
  return (
    <div className="flex items-end justify-around pb-7" style={{ height: HEIGHT }}>
      {SHAPE.map((part, i) => (
        <m.div
          key={part}
          {...pulse(i)}
          className="w-8 rounded-t-md bg-hover"
          style={{ height: `${part * 100}%` }}
        />
      ))}
    </div>
  );
}
