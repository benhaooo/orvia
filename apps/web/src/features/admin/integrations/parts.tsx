import type { ReactNode } from "react";

import { FeishuGlyph } from "@/features/auth";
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
      {s.tone !== "neutral" && (
        <span
          className={cx(
            "h-1.5 w-1.5 rounded-full",
            s.tone === "ok" ? "bg-ok" : s.tone === "warn" ? "bg-warn" : "bg-bad",
          )}
        />
      )}
      {s.text}
    </Badge>
  );
}

/**
 * 各平台对应的官方应用图标。图标均来自各厂商开源图标库：飞书来自字节跳动 IconPark（Apache-2.0，定义于 features/auth），
 * 钉钉来自 Ant Design Icons（MIT），企业微信来自腾讯 TDesign Icons（MIT）。
 */
const LOGOS: Record<string, { bg: string; fg: string; viewBox: string; logo: ReactNode }> = {
  feishu: {
    bg: "#ffffff",
    fg: "#3370ff",
    viewBox: "0 0 48 48",
    logo: <FeishuGlyph />,
  },
  dingtalk: {
    bg: "#1677ff",
    fg: "#ffffff",
    viewBox: "0 0 1024 1024",
    logo: (
      <path
        fill="currentColor"
        d="M573.7 252.5C422.5 197.4 201.3 96.7 201.3 96.7c-15.7-4.1-17.9 11.1-17.9 11.1c-5 61.1 33.6 160.5 53.6 182.8c19.9 22.3 319.1 113.7 319.1 113.7S326 357.9 270.5 341.9c-55.6-16-37.9 17.8-37.9 17.8c11.4 61.7 64.9 131.8 107.2 138.4c42.2 6.6 220.1 4 220.1 4s-35.5 4.1-93.2 11.9c-42.7 5.8-97 12.5-111.1 17.8c-33.1 12.5 24 62.6 24 62.6c84.7 76.8 129.7 50.5 129.7 50.5c33.3-10.7 61.4-18.5 85.2-24.2L565 743.1h84.6L603 928l205.3-271.9H700.8l22.3-38.7c.3.5.4.8.4.8S799.8 496.1 829 433.8l.6-1h-.1c5-10.8 8.6-19.7 10-25.8c17-71.3-114.5-99.4-265.8-154.5"
      />
    ),
  },
  wecom: {
    bg: "#0082ef",
    fg: "#ffffff",
    viewBox: "0 0 24 24",
    logo: (
      <path
        fill="currentColor"
        d="m17.326 8.158l-.003-.007a6.6 6.6 0 0 0-1.178-1.674c-1.266-1.307-3.067-2.19-5.102-2.417a9.3 9.3 0 0 0-2.124 0h-.001c-2.061.228-3.882 1.107-5.14 2.405a6.7 6.7 0 0 0-1.194 1.682A5.7 5.7 0 0 0 2 10.657c0 1.106.332 2.218.988 3.201l.006.01c.391.594 1.092 1.39 1.637 1.83l.983.793l-.208.875l.527-.267l.708-.358l.761.225c.467.137.955.227 1.517.29h.005q.515.06 1.026.059c.355 0 .724-.02 1.095-.06a9 9 0 0 0 1.346-.258c.095.7.43 1.337.932 1.81c-.658.208-1.352.358-2.061.436c-.442.048-.883.072-1.312.072q-.627 0-1.253-.072a10.7 10.7 0 0 1-1.861-.36l-2.84 1.438s-.29.131-.44.131c-.418 0-.702-.285-.702-.704c0-.252.067-.598.128-.84l.394-1.653c-.728-.586-1.563-1.544-2.052-2.287A7.76 7.76 0 0 1 0 10.658a7.7 7.7 0 0 1 .787-3.39a8.7 8.7 0 0 1 1.551-2.19c1.61-1.665 3.878-2.73 6.359-3.006a11.3 11.3 0 0 1 2.565 0c2.47.275 4.712 1.353 6.323 3.017a8.6 8.6 0 0 1 1.539 2.192c.466.945.769 1.937.769 2.978a3.06 3.06 0 0 0-2-.005c-.001-.644-.189-1.329-.564-2.09zm4.125 6.977l-.024-.024l-.024-.018l-.024-.018l-.096-.095a4.24 4.24 0 0 1-1.169-2.192q0-.038-.006-.075l-.006-.056l-.035-.144a1.3 1.3 0 0 0-.358-.61a1.386 1.386 0 0 0-1.957 0a1.4 1.4 0 0 0 0 1.963c.191.191.418.311.668.371c.024.012.06.012.084.012q.019 0 .041.006q.023.005.042.006a4.24 4.24 0 0 1 2.231 1.186c.048.048.096.095.131.143a.323.323 0 0 0 .466 0a.35.35 0 0 0 .036-.455m-1.05 4.37l-.025.025c-.119.096-.31.096-.453-.036a.326.326 0 0 1 0-.467c.047-.036.094-.083.141-.13l.002-.002a4.27 4.27 0 0 0 1.187-2.28q.005-.024.006-.043c0-.024 0-.06.012-.084a1.386 1.386 0 0 1 2.326-.67a1.4 1.4 0 0 1 0 1.964c-.167.18-.382.299-.608.359l-.143.036l-.057.005q-.035.006-.075.007a4.2 4.2 0 0 0-2.183 1.173l-.095.096q-.009.01-.018.024t-.018.024m-4.392-1.053l.024.024l.024.018q.015.009.024.018l.096.096a4.25 4.25 0 0 1 1.169 2.19q0 .04.006.076q.005.03.006.057l.035.143c.06.228.18.443.358.611c.537.539 1.42.539 1.957 0a1.4 1.4 0 0 0 0-1.964a1.4 1.4 0 0 0-.668-.371c-.024-.012-.06-.012-.084-.012q-.018 0-.041-.006l-.042-.006a4.25 4.25 0 0 1-2.231-1.185a1.4 1.4 0 0 1-.131-.144a.323.323 0 0 0-.466 0a.325.325 0 0 0-.036.455m1.039-4.358l.024-.024a.32.32 0 0 1 .453.035a.326.326 0 0 1 0 .467c-.047.036-.094.083-.141.13l-.002.002a4.27 4.27 0 0 0-1.187 2.281l-.006.042c0 .024 0 .06-.012.084a1.386 1.386 0 0 1-2.326.67a1.4 1.4 0 0 1 0-1.963c.166-.18.381-.3.608-.36l.143-.035q.026 0 .056-.006q.037-.005.075-.006a4.2 4.2 0 0 0 2.183-1.174l.096-.095l.018-.025z"
      />
    ),
  },
};

export function PlatformMark({
  id,
  size = "h-11 w-11",
  muted,
}: {
  id: string;
  size?: string;
  muted?: boolean;
}) {
  if (id === "web")
    return (
      <span
        className={cx("grid shrink-0 place-items-center rounded-[14px] bg-sunken text-muted", size)}
      >
        <Globe className="h-5 w-5" />
      </span>
    );
  const m = LOGOS[id];
  if (!m)
    return (
      <span
        className={cx(
          "grid shrink-0 place-items-center rounded-[14px] bg-sunken font-semibold text-faint",
          size,
        )}
      >
        {id.slice(0, 1)}
      </span>
    );
  return (
    <span
      className={cx(
        "grid shrink-0 place-items-center rounded-[14px] shadow-[inset_0_0_0_1px_rgb(128_128_128/0.2)]",
        size,
        muted && "bg-sunken text-faint",
      )}
      style={muted ? undefined : { background: m.bg, color: m.fg }}
    >
      <svg viewBox={m.viewBox} className="h-[56%] w-[56%]" aria-hidden>
        {m.logo}
      </svg>
    </span>
  );
}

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
  if (state === "warn")
    return <span className={cx(cls, "bg-warn/12 text-[12px] font-bold text-warn")}>!</span>;
  return <span className={cx(cls, "bg-sunken text-faint")}>–</span>;
}

export function Stat({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="min-w-0">
      <div className="text-[20px] leading-none font-semibold tracking-tight tabular-nums">
        {value}
      </div>
      <div className="mt-1.5 truncate text-[12px] text-faint">{label}</div>
    </div>
  );
}
