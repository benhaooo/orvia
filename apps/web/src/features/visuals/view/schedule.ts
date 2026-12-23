import { list, number, record, text, type Props } from "./props";

export interface Schedule {
  tasks: { name: string; from: number; to: number; range: string; tone: unknown }[];
  /** 时间轴的起止，都取整到格子边界。 */
  start: number;
  end: number;
  /** 标签上写明了起止时间：任务还没写完时，已经画出的条也不会再变。 */
  fixed: boolean;
  ticks: { at: number; label: string }[];
}

const DAY = 86_400_000;
const MAX_TASKS = 40;

/**
 * 读取 `<gantt unit start end tasks/>`，标签上的 start、end 是整张图的起止。起止都包含在内：第 1 周到第 2 周占两格。
 * 没有可画的内容时返回 null。maxTicks 是刻度最多几个。
 */
export function scheduleModel(props: Props, maxTicks = 12): Schedule | null {
  const raw = list(props.tasks).flatMap((t) => {
    const spec = record(t);
    const name = text(spec.name) ?? text(spec.label);
    const from = when(spec.start);
    const to = when(spec.end) ?? from;
    if (name === undefined || !from || !to || from.dated !== to.dated) return [];
    const [a, b] = from.at <= to.at ? [from, to] : [to, from];
    return [{ name, a, b, tone: spec.tone }];
  });
  const [first] = raw;
  if (!first) return null;
  const { dated } = first.a;
  const tasks = raw.filter((t) => t.a.dated === dated).slice(0, MAX_TASKS);
  const bounds = [when(props.start), when(props.end)].flatMap((b) =>
    b?.dated === dated ? [b.at] : [],
  );
  const start = Math.min(...bounds, ...tasks.map((t) => t.a.at));
  const end = Math.max(...bounds, ...tasks.map((t) => t.b.at)) + 1;
  const unit = text(props.unit) ?? "周";
  const label = (at: number) => (dated ? date(at) : String(at));
  const step = Math.ceil((end - start) / Math.max(maxTicks, 1));
  return {
    tasks: tasks.map(({ name, a, b, tone }) => {
      const range = a.at === b.at ? label(a.at) : `${label(a.at)}–${label(b.at)}`;
      return { name, from: a.at, to: b.at + 1, range: dated ? range : `第 ${range} ${unit}`, tone };
    }),
    start,
    end,
    fixed: bounds.length === 2,
    ticks: Array.from({ length: Math.ceil((end - start) / step) }, (_, i) => ({
      at: start + i * step,
      label: label(start + i * step),
    })),
  };
}

/** 数字是第几周（天、月），`2026-01-05` 这样的日期换成天数。 */
function when(v: unknown): { at: number; dated: boolean } | null {
  const n = number(v);
  if (n !== undefined) return { at: Math.floor(n), dated: false };
  const parts = /^(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})/.exec(text(v) ?? "");
  if (!parts) return null;
  const [, y, m, d] = parts.map(Number);
  return { at: Math.round(Date.UTC(y, m - 1, d) / DAY), dated: true };
}

function date(day: number): string {
  const d = new Date(day * DAY);
  return `${d.getUTCMonth() + 1}/${d.getUTCDate()}`;
}
