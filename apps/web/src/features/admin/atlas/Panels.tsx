import { useEffect, useRef, useState } from "react";

import { fmtNum, fmtTime } from "@/lib/format";
import { cx } from "@/ui";

import { toneColor, type Theme } from "./theme";
import type { Tick, Tone } from "./types";

export function Stats({
  items,
  strip,
}: {
  items: { label: string; value: number; suffix?: string }[];
  strip?: boolean;
}) {
  return (
    <div className={cx("grid gap-2", strip ? "grid-cols-4" : "grid-cols-2")}>
      {items.map((s) => (
        <div
          key={s.label}
          className={cx(
            "min-w-0 rounded-xl",
            strip
              ? "border border-line bg-panel/85 px-2.5 py-2 shadow-soft backdrop-blur sm:px-3.5 sm:py-3"
              : "bg-sunken px-3.5 py-3",
          )}
        >
          <div
            className={cx(
              "leading-none font-semibold tracking-tight whitespace-nowrap tabular-nums",
              strip ? "text-[17px] sm:text-[22px]" : "text-[22px]",
            )}
          >
            <CountUp value={s.value} />
            {s.suffix && (
              <span className="ml-0.5 text-[13px] font-normal text-faint">{s.suffix}</span>
            )}
          </div>
          <div className="mt-1.5 truncate text-[11px] text-faint sm:text-[12px]">{s.label}</div>
        </div>
      ))}
    </div>
  );
}

function CountUp({ value }: { value: number }) {
  const [v, setV] = useState(0);
  const from = useRef(0);
  useEffect(() => {
    const start = performance.now();
    const a = from.current;
    let raf = 0;
    const tick = (t: number) => {
      const k = Math.min(1, (t - start) / 900);
      const val = Math.round(a + (value - a) * (1 - Math.pow(1 - k, 3)));
      from.current = val;
      setV(val);
      if (k < 1) raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [value]);
  return <>{fmtNum(v)}</>;
}

const TONES: [Tone, string][] = [
  ["request", "提问"],
  ["call", "调用资源"],
  ["reply", "回复"],
  ["error", "失败"],
];

export function Legend({ theme }: { theme: Theme }) {
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-muted">
      {TONES.map(([tone, label]) => (
        <span key={tone} className="flex items-center gap-1.5">
          <span className="h-2 w-2 rounded-full" style={{ background: toneColor(theme, tone) }} />
          {label}
        </span>
      ))}
    </div>
  );
}

export function Feed({ ticks, theme, replay }: { ticks: Tick[]; theme: Theme; replay: boolean }) {
  if (ticks.length === 0)
    return <p className="px-1 py-6 text-center text-[13px] text-faint">还没有新的动态</p>;
  return (
    <ol className="space-y-px">
      {ticks.map((t) => (
        <li
          key={t.key}
          className="fade-up flex items-start gap-2.5 rounded-lg px-2 py-2 hover:bg-hover/60"
        >
          <span
            className="mt-[7px] h-1.5 w-1.5 shrink-0 rounded-full"
            style={{ background: toneColor(theme, t.tone) }}
          />
          <span className="min-w-0 flex-1 text-[13.5px] leading-snug">
            <span className="font-medium">{t.who}</span>
            <span className="text-muted"> · {t.what}</span>
          </span>
          <span className="shrink-0 pt-px text-[12px] text-faint tabular-nums">
            {replay
              ? fmtTime(t.at)
              : t.at.toLocaleTimeString("zh-CN", {
                  hour: "2-digit",
                  minute: "2-digit",
                  hour12: false,
                })}
          </span>
        </li>
      ))}
    </ol>
  );
}
