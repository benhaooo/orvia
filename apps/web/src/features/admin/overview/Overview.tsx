import { useState } from "react";

import { fmtNum, pct } from "@/lib/format";
import { Card, Empty } from "@/ui";
import { Spinner } from "@/ui/icons";

import { useOverview } from "../api";
import { Page } from "../Page";
import type { Overview as Data } from "../types";

const RANGES = [7, 30, 90];
const SOURCE_LABEL: Record<string, string> = { feishu: "飞书", web: "网页", scheduled: "定时任务" };

export function Overview() {
  const [days, setDays] = useState(30);
  const { data, error } = useOverview(days);

  return (
    <Page
      title="概览"
      desc="员工用了多少、用在哪里"
      actions={
        <div className="flex rounded-lg border border-line bg-panel p-0.5 text-sm">
          {RANGES.map((d) => (
            <button
              key={d}
              onClick={() => setDays(d)}
              className={`rounded-md px-3 py-1 ${d === days ? "bg-accent-soft font-medium text-accent" : "text-muted hover:text-fg"}`}
            >
              近 {d} 天
            </button>
          ))}
        </div>
      }
    >
      {error ? (
        <Card>
          <Empty>{error.message}</Empty>
        </Card>
      ) : !data ? (
        <div className="grid h-60 place-items-center">
          <Spinner className="h-5 w-5 text-faint" />
        </div>
      ) : (
        <div className="space-y-5">
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <Stat
              label="对话次数"
              value={fmtNum(data.totals.runs)}
              sub={`完成 ${pct(data.totals.succeeded, data.totals.runs)}`}
            />
            <Stat label="使用人数" value={fmtNum(data.totals.users)} sub="至少用过一次" />
            <Stat
              label="工具调用"
              value={fmtNum(data.totals.toolCalls)}
              sub={data.totals.toolErrors ? `${data.totals.toolErrors} 次失败` : "全部成功"}
            />
            <Stat
              label="模型用量"
              value={fmtNum(data.totals.tokens)}
              sub={`tokens · 约 $${data.totals.cost.toFixed(2)}`}
            />
          </div>

          <Card className="p-5">
            <div className="mb-4 flex items-baseline justify-between">
              <h2 className="text-sm font-medium">每天的对话次数</h2>
              <span className="text-xs text-faint">
                {data.daily.length ? `${data.daily.length} 天有使用` : ""}
              </span>
            </div>
            <DailyBars daily={data.daily} days={days} />
          </Card>

          <div className="grid gap-5 lg:grid-cols-3">
            <Breakdown
              title="按智能体"
              rows={data.byAgent.map((r) => ({
                name: r.name,
                value: r.runs,
                note: `${fmtNum(r.tokens)} tokens`,
              }))}
              unit="次"
            />
            <Breakdown
              title="最活跃的人"
              rows={data.byUser.map((r) => ({
                name: r.name,
                value: r.runs,
                note: `${fmtNum(r.tokens)} tokens`,
              }))}
              unit="次"
            />
            <Breakdown
              title="工具"
              rows={data.byTool.map((r) => ({
                name: r.label,
                value: r.calls,
                note: r.errors ? `${r.errors} 次失败` : undefined,
              }))}
              unit="次"
            />
          </div>

          {data.byConnector.length > 0 && (
            <Breakdown
              title="连接器使用"
              rows={data.byConnector.map((r) => ({
                name: r.name,
                value: r.calls,
                note:
                  [
                    r.people ? `${r.people} 人用过` : "",
                    r.errors ? `失败率 ${pct(r.errors, r.calls)}` : "",
                  ]
                    .filter(Boolean)
                    .join(" · ") || undefined,
              }))}
              unit="次"
            />
          )}

          {data.bySource.length > 0 && (
            <Card className="p-5">
              <h2 className="mb-3 text-sm font-medium">入口</h2>
              <SourceSplit rows={data.bySource} />
            </Card>
          )}
        </div>
      )}
    </Page>
  );
}

function Stat({ label, value, sub }: { label: string; value: string; sub: string }) {
  return (
    <Card className="px-5 py-4">
      <div className="text-[13px] text-muted">{label}</div>
      <div className="mt-1.5 text-[28px] leading-none font-semibold tracking-tight tabular-nums">
        {value}
      </div>
      <div className="mt-2 text-xs text-faint">{sub}</div>
    </Card>
  );
}

function DailyBars({ daily, days }: { daily: Data["daily"]; days: number }) {
  const [hover, setHover] = useState<number | null>(null);
  const [now] = useState(Date.now);
  const byDay = new Map(daily.map((d) => [d.day, d]));
  const slots = Array.from({ length: days }, (_, i) => {
    const d = new Date(now - (days - 1 - i) * 86_400_000);
    const key = d.toLocaleDateString("sv-SE", { timeZone: "Asia/Shanghai" });
    return { key, label: `${d.getMonth() + 1}/${d.getDate()}`, row: byDay.get(key) };
  });
  const max = Math.max(1, ...slots.map((s) => s.row?.runs ?? 0));
  const ticks = niceTicks(max);
  const top = ticks.at(-1)!;

  if (daily.length === 0) return <Empty>这段时间还没有人使用</Empty>;

  const H = 180;
  return (
    <div className="relative">
      <div className="flex gap-3">
        <div
          className="relative w-8 shrink-0 text-right text-[11px] text-faint tabular-nums"
          style={{ height: H }}
        >
          {ticks.map((t) => (
            <span
              key={t}
              className="absolute right-0 -translate-y-1/2"
              style={{ top: H - (t / top) * H }}
            >
              {t}
            </span>
          ))}
        </div>
        <div className="relative flex-1" style={{ height: H }} onMouseLeave={() => setHover(null)}>
          {ticks.map((t) => (
            <div
              key={t}
              className="absolute inset-x-0 border-t border-line/70"
              style={{ top: H - (t / top) * H }}
            />
          ))}
          <div className="absolute inset-0 flex items-end gap-[2px]">
            {slots.map((s, i) => {
              const v = s.row?.runs ?? 0;
              return (
                <div
                  key={s.key}
                  className="relative flex h-full flex-1 items-end"
                  onMouseEnter={() => setHover(i)}
                >
                  <div
                    className="w-full rounded-t-[4px] transition-colors"
                    style={{
                      height: v ? Math.max(2, (v / top) * H) : 0,
                      background: "var(--accent)",
                      opacity: hover === null || hover === i ? 1 : 0.45,
                    }}
                  />
                </div>
              );
            })}
          </div>
          {hover !== null && (
            <Tooltip x={(hover + 0.5) / slots.length}>
              <div className="font-medium">{slots[hover].key}</div>
              <div className="mt-0.5 text-muted">
                {slots[hover].row ? (
                  <>
                    {slots[hover].row.runs} 次对话 · {slots[hover].row.users} 人 ·{" "}
                    {fmtNum(slots[hover].row.tokens)} tokens
                  </>
                ) : (
                  "没有使用"
                )}
              </div>
            </Tooltip>
          )}
        </div>
      </div>
      <div className="mt-2 ml-11 flex justify-between text-[11px] text-faint">
        <span>{slots[0].label}</span>
        <span>{slots[Math.floor(slots.length / 2)].label}</span>
        <span>{slots.at(-1)!.label}</span>
      </div>
    </div>
  );
}

function Tooltip({ x, children }: { x: number; children: React.ReactNode }) {
  return (
    <div
      className="pointer-events-none absolute -top-2 z-10 -translate-y-full rounded-lg border border-line bg-panel px-3 py-2 text-xs whitespace-nowrap shadow-lg"
      style={{
        left: `${x * 100}%`,
        transform: `translate(${x > 0.75 ? "-100%" : x < 0.25 ? "0" : "-50%"}, -100%)`,
      }}
    >
      {children}
    </div>
  );
}

function niceTicks(max: number): number[] {
  const step =
    [1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000].find((s) => max / s <= 4) ??
    Math.ceil(max / 4);
  const top = Math.ceil(max / step) * step;
  return Array.from({ length: top / step + 1 }, (_, i) => i * step);
}

function Breakdown({
  title,
  rows,
  unit,
}: {
  title: string;
  rows: { name: string; value: number; note?: string }[];
  unit: string;
}) {
  const max = Math.max(1, ...rows.map((r) => r.value));
  return (
    <Card className="p-5">
      <h2 className="mb-4 text-sm font-medium">{title}</h2>
      {rows.length === 0 ? (
        <Empty>暂无数据</Empty>
      ) : (
        <ul className="space-y-3.5">
          {rows.map((r) => (
            <li key={r.name}>
              <div className="mb-1.5 flex items-baseline justify-between gap-3 text-sm">
                <span className="truncate">{r.name}</span>
                <span className="shrink-0 text-muted tabular-nums">
                  {fmtNum(r.value)} {unit}
                </span>
              </div>
              <div className="h-1.5 overflow-hidden rounded-full bg-sunken">
                <div
                  className="h-full rounded-full bg-accent"
                  style={{ width: `${(r.value / max) * 100}%` }}
                />
              </div>
              {r.note && <div className="mt-1 text-[11px] text-faint">{r.note}</div>}
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function SourceSplit({ rows }: { rows: Data["bySource"] }) {
  const total = rows.reduce((a, r) => a + r.runs, 0);
  return (
    <div className="grid gap-x-8 gap-y-2 sm:grid-cols-2">
      {rows.map((r) => (
        <div
          key={r.source}
          className="flex items-baseline justify-between border-b border-line/70 py-2 text-sm last:border-0"
        >
          <span>{SOURCE_LABEL[r.source] ?? r.source}</span>
          <span className="text-muted tabular-nums">
            {fmtNum(r.runs)} 次 · {pct(r.runs, total)}
          </span>
        </div>
      ))}
    </div>
  );
}
