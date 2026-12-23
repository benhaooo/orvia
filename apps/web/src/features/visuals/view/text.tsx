import { createContext, createElement, use, type ReactNode } from "react";

import { Badge as UiBadge, cx } from "@/ui";
import * as I from "@/ui/icons";

import { color, pick, text, type ViewProps } from "./props";

const SIZE: Record<string, string> = {
  xs: "text-[12px]",
  sm: "text-[13.5px]",
  md: "text-[15px]",
  lg: "text-[18px]",
  xl: "text-[22px]",
  "2xl": "text-[28px]",
};
const WEIGHT: Record<string, string> = {
  medium: "font-medium",
  semibold: "font-semibold",
  bold: "font-semibold",
};

const ALIGN: Record<string, string> = {
  center: "text-center",
  end: "text-right",
  right: "text-right",
};

/** 文字标签套在文字标签里时排在同一行：`<text>合计 <text color="danger">3</text></text>`。 */
const Inside = createContext(false);

function Line({ className, children }: { className: string; children: ReactNode }) {
  const Tag = use(Inside) ? "span" : "div";
  return (
    <Tag className={cx("min-w-0 break-words", className)}>
      <Inside value>{children}</Inside>
    </Tag>
  );
}

const line = (base: { size: string; color?: string; weight?: string }) =>
  function TextLine({ props, children }: ViewProps) {
    return (
      <Line
        className={cx(
          pick(SIZE, props.size, base.size),
          color(props.color, base.color),
          pick(WEIGHT, props.weight, base.weight ?? ""),
          pick(ALIGN, props.align, ""),
          !!props.tabularNums && "tabular-nums",
        )}
      >
        {children}
      </Line>
    );
  };

export const Text = line({ size: "" });
export const Caption = line({ size: SIZE.sm, color: "text-muted" });
export const Label = line({ size: SIZE.sm, weight: "font-medium" });
export const Title = line({ size: SIZE.lg, weight: "font-semibold tracking-tight" });

export const Bold = ({ children }: ViewProps) => (
  <strong className="font-semibold">{children}</strong>
);

export const Code = ({ children }: ViewProps) => (
  <code className="rounded-md border border-line bg-sunken px-1.5 py-0.5 font-mono text-[0.86em] break-words">
    {children}
  </code>
);

export const Pre = ({ children }: ViewProps) => (
  <pre className="overflow-x-auto rounded-xl border border-line bg-sunken px-3.5 py-3 font-mono text-[12.5px] leading-relaxed">
    {children}
  </pre>
);

export function Link({ props, children }: ViewProps) {
  const href = text(props.href);
  // 只放行网页地址：模型写出的 `javascript:` 链接会在主站里执行。
  if (!href || !/^https?:\/\//i.test(href)) return <>{children}</>;
  return (
    <a href={href} target="_blank" rel="noreferrer" className="text-accent hover:underline">
      {children}
    </a>
  );
}

const TONE: Record<string, "neutral" | "accent" | "ok" | "warn" | "bad"> = {
  success: "ok",
  warning: "warn",
  danger: "bad",
  info: "accent",
  accent: "accent",
};

export const Badge = ({ props, children }: ViewProps) => (
  <UiBadge tone={pick(TONE, props.color, "neutral")} className="leading-snug! whitespace-normal!">
    <Inside value>{children}</Inside>
  </UiBadge>
);

// 名字沿用 Lucide 的叫法，模型对它最熟；提示词里列出了这些名字。
const ICONS: Record<string, (p: { className?: string }) => ReactNode> = {
  "alert-triangle": I.Alert,
  "arrow-down": I.ArrowDown,
  "arrow-up": I.ArrowUp,
  "arrow-left": I.ArrowLeft,
  "arrow-right": I.ArrowRight,
  building: I.Building,
  calendar: I.Calendar,
  chart: I.Chart,
  check: I.Check,
  "check-circle": I.Success,
  clock: I.Clock,
  database: I.Database,
  file: I.Doc,
  globe: I.Globe,
  info: I.Info,
  lightbulb: I.Lightbulb,
  lock: I.Lock,
  mail: I.Mail,
  message: I.Message,
  minus: I.Minus,
  monitor: I.Monitor,
  plus: I.Plus,
  search: I.Search,
  shield: I.Shield,
  star: I.Star,
  target: I.Target,
  "trending-down": I.TrendDown,
  "trending-up": I.TrendUp,
  user: I.User,
  users: I.Users,
  wallet: I.Wallet,
  x: I.X,
  zap: I.Zap,
};

const GLYPH: Record<string, string> = {
  xs: "h-3 w-3",
  sm: "h-3.5 w-3.5",
  lg: "h-5 w-5",
  xl: "h-6 w-6",
  "2xl": "h-8 w-8",
};

export function Icon({ props }: ViewProps) {
  const Glyph = pick(ICONS, props.name, null);
  return (
    Glyph && (
      <span className={cx("inline-flex shrink-0 align-[-0.15em]", color(props.color))}>
        {createElement(Glyph, { className: pick(GLYPH, props.size, "h-4 w-4") })}
      </span>
    )
  );
}
