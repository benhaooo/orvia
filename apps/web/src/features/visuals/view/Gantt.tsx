import { useState } from "react";

import { cx } from "@/ui";

import { FRAME } from "./frame";
import { useWidth } from "./measure";
import { enter, fade, m, timed } from "./motion";
import { pick, type ViewProps } from "./props";
import { scheduleModel } from "./schedule";

const BAR: Record<string, string> = {
  info: "bg-accent",
  success: "bg-(--chart-6)",
  warning: "bg-(--chart-4)",
  danger: "bg-(--chart-8)",
};

/** 甘特图：每件事从什么时候做到什么时候，哪些同时进行。 */
export function Gantt({ props }: ViewProps) {
  const [ref, width] = useWidth();
  const [active, setActive] = useState<number | null>(null);
  // 时间轴大约占三分之二，一个刻度留 44px，日期才不会挤在一起。
  const model = scheduleModel(props, Math.min(Math.floor((width * 0.66) / 44), 12));
  if (!model) return null;
  const { tasks, start, end, ticks } = model;
  // 不知道整张图到什么时候结束，后面来一个更晚的任务，画好的条都会变短，所以先只列任务。
  const waiting = !!props.unfinished && !model.fixed;
  const share = (at: number) => `${((at - start) / (end - start)) * 100}%`;
  return (
    <div
      ref={ref}
      className={cx(FRAME, "grid grid-cols-[max(26%,96px)_1fr] text-[13.5px]")}
      onPointerLeave={() => setActive(null)}
    >
      <span />
      <div className="relative h-6 text-[11.5px] text-faint tabular-nums">
        {(waiting ? [] : ticks).map((t) => (
          <span
            key={t.at}
            className="absolute -translate-x-1/2"
            style={{ left: share(t.at + 0.5) }}
          >
            {t.label}
          </span>
        ))}
      </div>
      {tasks.map((t, i) => {
        const dim = fade(active !== null && active !== i);
        return (
          // oxlint-disable-next-line react/no-array-index-key -- 名称可能重复，任务没有别的标识
          <div key={i} className="contents" onPointerMove={() => setActive(i)}>
            <m.div className="py-[5px] pr-4 leading-[19px]" initial={{ opacity: 0 }} animate={dim}>
              <div>{t.name}</div>
              <div className="text-[12px] leading-[17px] text-muted tabular-nums">{t.range}</div>
            </m.div>
            <div className="relative">
              {(waiting ? [] : ticks).map((tick) => (
                <span
                  key={tick.at}
                  className="absolute inset-y-0 w-px bg-line"
                  style={{ left: share(tick.at) }}
                />
              ))}
              {!waiting && (
                <span
                  className="absolute inset-y-0 flex min-w-1.5 items-center pr-px pl-0.5"
                  style={{ left: share(t.from), width: share(start + t.to - t.from) }}
                >
                  <m.span
                    className={cx("h-5 min-w-1 rounded-md", pick(BAR, t.tone, "bg-(--chart-1)"))}
                    initial={{ width: "0%" }}
                    animate={{ ...dim, width: "100%" }}
                    transition={timed({ width: enter() })}
                  />
                </span>
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}
