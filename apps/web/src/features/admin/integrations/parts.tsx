import type { ReactNode } from "react";
import { Badge, cx } from "@/ui";
import { Check, Globe, X } from "@/ui/icons";
import type { Check as CheckT, PlatformStatus } from "./types";

const STATUS: Record<PlatformStatus, { text: string; tone: "ok" | "warn" | "bad" | "neutral" }> = {
  connected: { text: "运行正常", tone: "ok" },
  attention: { text: "需要注意", tone: "warn" },
  error: { text: "连接异常", tone: "bad" },
  off: { text: "已停用", tone: "neutral" },
  not_configured: { text: "未接入", tone: "neutral" },
  unavailable: { text: "即将支持", tone: "neutral" },
};

export function StatusBadge({ status }: { status: PlatformStatus }) {
  const s = STATUS[status];
  return (
    <Badge tone={s.tone}>
      {s.tone !== "neutral" && <span className={cx("h-1.5 w-1.5 rounded-full", s.tone === "ok" ? "bg-ok" : s.tone === "warn" ? "bg-warn" : "bg-bad")} />}
      {s.text}
    </Badge>
  );
}

const MARK: Record<string, { char?: string; hue?: number }> = {
  feishu: { char: "飞", hue: 222 },
  dingtalk: { char: "钉", hue: 205 },
  wecom: { char: "企", hue: 152 },
};

/** A platform's tile: a soft coloured square with its first character (not the vendor's logo). */
export function PlatformMark({ id, size = "h-11 w-11 text-[17px]", muted }: { id: string; size?: string; muted?: boolean }) {
  if (id === "web")
    return (
      <span className={cx("grid shrink-0 place-items-center rounded-[14px] bg-sunken text-muted", size)}>
        <Globe className="h-5 w-5" />
      </span>
    );
  const m = MARK[id] ?? { char: id.slice(0, 1), hue: 222 };
  return (
    <span
      className={cx("grid shrink-0 place-items-center rounded-[14px] font-semibold", size, muted ? "bg-sunken text-faint" : "text-white")}
      style={muted ? undefined : { background: `linear-gradient(145deg, hsl(${m.hue} 80% 60%), hsl(${(m.hue ?? 0) + 14} 72% 46%))` }}
    >
      {m.char}
    </span>
  );
}

/** Health checks as a list: icon, what, and what to do about it. */
export function Checks({ checks }: { checks: CheckT[] }) {
  return (
    <ul className="divide-y divide-line">
      {checks.map((c) => (
        <li key={c.id} className="flex items-start gap-3 px-5 py-3.5">
          <StateIcon state={c.state} />
          <div className="min-w-0 flex-1">
            <div className="text-[14px] font-medium">{c.label}</div>
            <div className="mt-0.5 text-[13px] leading-relaxed text-muted">{c.detail}</div>
          </div>
        </li>
      ))}
    </ul>
  );
}

function StateIcon({ state }: { state: CheckT["state"] }) {
  const cls = "mt-0.5 grid h-5 w-5 shrink-0 place-items-center rounded-full";
  if (state === "ok")
    return (
      <span className={cx(cls, "bg-ok/12 text-ok")}>
        <Check className="h-3 w-3" />
      </span>
    );
  if (state === "error")
    return (
      <span className={cx(cls, "bg-bad/12 text-bad")}>
        <X className="h-3 w-3" />
      </span>
    );
  if (state === "warn") return <span className={cx(cls, "bg-warn/12 text-[12px] font-bold text-warn")}>!</span>;
  return <span className={cx(cls, "bg-sunken text-faint")}>–</span>;
}

/** A number with a caption, for summary rows. */
export function Stat({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="min-w-0">
      <div className="text-[20px] leading-none font-semibold tracking-tight tabular-nums">{value}</div>
      <div className="mt-1.5 truncate text-[12px] text-faint">{label}</div>
    </div>
  );
}
