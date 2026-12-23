// 底色、边框和圆角。模型只能选颜色名和深浅，实际颜色都从设计令牌算出来，深色模式才不会乱。

import type { CSSProperties } from "react";

import { cx } from "@/ui";

import { number, pick, size, space, type Props } from "./props";

/** 蓝色到红色和图表各系列用同一组颜色；后面几个表示好坏或提醒。 */
const HUE: Record<string, string> = {
  blue: "var(--chart-1)",
  orange: "var(--chart-2)",
  teal: "var(--chart-3)",
  yellow: "var(--chart-4)",
  pink: "var(--chart-5)",
  green: "var(--chart-6)",
  purple: "var(--chart-7)",
  red: "var(--chart-8)",
  gray: "var(--faint)",
  info: "var(--accent)",
  accent: "var(--accent)",
  success: "var(--ok)",
  warning: "var(--warn)",
  danger: "var(--bad)",
};
const hue = (v: unknown) => pick<string | undefined>(HUE, v, undefined);

const RADIUS: Record<string, number> = { none: 0, sm: 6, md: 10, lg: 14, xl: 18, full: 9999 };

/** 有自己的底色或边框，看得出是一整块。 */
export const isTile = (props: Props) =>
  !!props.border || props.background === "sunken" || !!hue(props.background ?? props.tone);

const faded = (part: number) => `color-mix(in oklab, var(--color-fg) ${part}%, transparent)`;

/** 由深浅表示数值时，底色会从很浅到很深，文字颜色跟着底色的亮度换；次要文字、分隔线和状态色也要跟着换。 */
function ink(fill: string): Record<string, string> {
  return {
    "--color-fg": `oklch(from ${fill} clamp(0.2, (0.66 - l) * 1000, 0.98) 0 0)`,
    "--color-muted": faded(85),
    "--color-faint": faded(65),
    "--color-line": faded(20),
    "--color-line-strong": faded(35),
    ...Object.fromEntries(
      ["accent", "ok", "warn", "bad"].map((name) => [`--color-${name}`, "var(--color-fg)"]),
    ),
  };
}

/**
 * box、row、card 共用的外观。base 是没写内边距和圆角时的取值：有底色或边框的是一块，文字不能贴着边。
 */
export function surface(
  props: Props,
  base: { padding?: number; radius?: number } = isTile(props) ? { padding: 12, radius: 12 } : {},
): { className: string; style: CSSProperties } {
  const color = hue(props.background ?? props.tone);
  const padding = space(props.padding) ?? base.padding;
  const heat = number(props.heat);
  const share = heat === undefined ? "var(--tint)" : `${8 + Math.min(Math.max(heat, 0), 1) * 84}%`;
  const fill = color && `color-mix(in oklab, ${color} ${share}, var(--surface))`;
  const edge = hue(props.border) ?? color;
  return {
    className: cx(
      !color && props.background === "sunken" && "bg-sunken",
      !!props.border && "border",
      !!props.border && !edge && "border-line-strong",
      props.border === "dashed" && "border-dashed",
    ),
    style: {
      // 很窄的格子左右少留一些，不然放不下字。
      padding: padding && `${padding}px min(${padding}px, 8%)`,
      borderRadius: pick(RADIUS, props.radius, base.radius),
      borderColor: edge && `color-mix(in oklab, ${edge} 45%, var(--surface))`,
      background: fill,
      minHeight: size(props.height)?.px,
      ...(fill && heat !== undefined && { ...ink(fill), color: "var(--color-fg)" }),
    },
  };
}
