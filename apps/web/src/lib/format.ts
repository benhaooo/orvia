// Formatting shared across the app. Times are shown in the browser's zone, Chinese conventions.

const DAY = 86_400_000;

/** 1,234 / 1.2 万 */
export const fmtNum = (n: number) => (n >= 10_000 ? `${(n / 10_000).toFixed(n >= 100_000 ? 0 : 1)} 万` : n.toLocaleString("zh-CN"));

/** "14:05" today, "11/16 14:05" otherwise. */
export function fmtTime(iso: string | Date | null) {
  if (!iso) return "—";
  const d = new Date(iso);
  const time = d.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", hour12: false });
  return d.toDateString() === new Date().toDateString() ? time : `${d.getMonth() + 1}/${d.getDate()} ${time}`;
}

/** For lists: "今天" / "昨天" / "3 天" / "11/2". */
export function fmtAgo(iso: string) {
  const start = new Date().setHours(0, 0, 0, 0);
  const t = Date.parse(iso);
  if (t >= start) return "今天";
  if (t >= start - DAY) return "昨天";
  const days = Math.ceil((start - t) / DAY);
  if (days < 7) return `${days} 天`;
  const d = new Date(t);
  return `${d.getMonth() + 1}/${d.getDate()}`;
}

/** "11/17 周二 09:00" */
export const fmtWhen = (iso: string | null) =>
  iso ? new Date(iso).toLocaleString("zh-CN", { month: "numeric", day: "numeric", weekday: "short", hour: "2-digit", minute: "2-digit", hour12: false }) : "—";

/** "12 秒" / "1 分 5 秒" */
export function fmtDuration(ms: number) {
  const s = Math.max(1, Math.round(ms / 1000));
  return s < 60 ? `${s} 秒` : `${Math.floor(s / 60)} 分${s % 60 ? ` ${s % 60} 秒` : ""}`;
}

export const pct = (a: number, b: number) => (b ? `${Math.round((a / b) * 100)}%` : "—");
