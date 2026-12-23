import { measure, number, pick, text, type Props } from "../props";

export type ChartType = "bar" | "line" | "pie";

export interface Series {
  key: string;
  label: string;
  color: string;
  format: (v: number) => string;
}

export interface ChartModel {
  type: ChartType;
  /** 横向条形图，适合名称较长的比较。 */
  horizontal: boolean;
  series: Series[];
  /** values 与 series 一一对应，缺数据或不是数字时为 null。 */
  rows: { name: string; values: (number | null)[]; note?: string }[];
  /** 目标线。 */
  target?: { value: number; label: string };
}

/** 配色只有 8 种，再多就分不清了，超出的系列不画。 */
const MAX_SERIES = 8;
const MAX_ROWS = 400;
const TYPES: Record<string, ChartType> = { bar: "bar", line: "line", pie: "pie" };

export const seriesColor = (i: number) => `var(--chart-${i + 1})`;

/** 读取 `<chart type x series data/>` 的属性；画不了时返回 null。标签还没写完时 rows 为空：后面可能还有目标线，会改变坐标轴。 */
export function chartModel(props: Props): ChartModel | null {
  const type = pick<ChartType>(TYPES, props.type, "bar");
  const x = text(props.x) ?? "name";
  const data = (Array.isArray(props.data) && !props.unfinished ? props.data : [])
    .filter((r): r is Props => typeof r === "object" && r !== null && !Array.isArray(r))
    .slice(0, MAX_ROWS);
  if (data.length === 0 && !props.unfinished) return null;
  const listed = (Array.isArray(props.series) ? props.series : []).flatMap((s: unknown) => {
    const spec = (typeof s === "object" && s ? s : { key: s }) as Props;
    const key = text(spec.key);
    return key === undefined ? [] : [{ ...spec, key }];
  });
  // 没写 series 时，把除名称以外的数字列都画出来。
  const specs: Props[] =
    listed.length > 0
      ? listed
      : Object.keys(data[0] ?? {})
          .filter((k) => k !== x && number(data[0][k]) !== undefined)
          .map((key) => ({ key }));
  const series = specs.slice(0, type === "pie" ? 1 : MAX_SERIES).map((s, i) => ({
    key: text(s.key)!,
    label: text(s.label) ?? text(s.key)!,
    color: seriesColor(i),
    format: (v: number) => measure(s, v),
  }));
  if (series.length === 0) return null;
  const notes = new Map(
    (Array.isArray(props.notes) ? (props.notes as unknown[]) : []).map((n) => {
      const spec = (typeof n === "object" && n ? n : {}) as Props;
      return [text(spec.x), text(spec.label)];
    }),
  );
  const goal = (typeof props.target === "object" ? props.target : { value: props.target }) as Props;
  const target = number(goal?.value);
  return {
    type,
    horizontal: !!props.horizontal,
    series,
    rows: data.map((r) => ({
      name: text(r[x]) ?? "",
      values: series.map((s) => number(r[s.key]) ?? null),
      note: notes.get(text(r[x])),
    })),
    ...(target !== undefined && {
      target: { value: target, label: text(goal.label) ?? `目标 ${series[0].format(target)}` },
    }),
  };
}

/** 坐标轴上的数字：一万以上用「万」「亿」缩写。 */
export function compact(v: number): string {
  const [unit, name] =
    Math.abs(v) >= 1e8 ? [1e8, "亿"] : Math.abs(v) >= 1e4 ? [1e4, "万"] : [1, ""];
  return `${(v / unit).toLocaleString("zh-CN", { maximumFractionDigits: 2 })}${name}`;
}

/** 从 0 或最小值起，覆盖全部数据的整数刻度，约 4 到 6 个。 */
export function ticks(values: (number | null)[]): number[] {
  const known = values.filter((v) => v !== null);
  const low = Math.min(0, ...known);
  const high = Math.max(0, ...known);
  const rough = (high - low || 1) / 4;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * power).find((s) => s >= rough * 0.999)!;
  const first = Math.floor(low / step);
  const last = Math.max(Math.ceil(high / step), first + 1);
  return Array.from({ length: last - first + 1 }, (_, i) =>
    Number(((first + i) * step).toPrecision(12)),
  );
}

export interface Slice {
  name: string;
  value: number;
  share: number;
  color: string;
}

/** 饼图的各块，保持数据的顺序。超过 8 块时留下最大的 7 块，其余并成「其他」。 */
export function slices(model: ChartModel): Slice[] {
  const all = model.rows.map((r) => ({ name: r.name, value: Math.max(r.values[0] ?? 0, 0) }));
  const total = all.reduce((sum, s) => sum + s.value, 0);
  const keep = all.length > MAX_SERIES ? MAX_SERIES - 1 : all.length;
  const least = all.map((s) => s.value).toSorted((a, b) => b - a)[keep - 1] ?? 0;
  const shown = all.filter((s) => s.value >= least).slice(0, keep);
  const rest = total - shown.reduce((sum, s) => sum + s.value, 0);
  // 颜色跟着数据的位置走，某一块变成 0 时其他块不换颜色。
  const out = shown.map((s, i) => ({ ...s, share: s.value / total, color: seriesColor(i) }));
  if (rest > 0) out.push({ name: "其他", value: rest, share: rest / total, color: "var(--faint)" });
  return out.filter((s) => s.value > 0);
}
