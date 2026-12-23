// 属性由模型给出，类型和取值都不可信：统一从这里读取，认不出的按没写处理。

import type { ReactNode } from "react";

import type { UiNode } from "../types";

export type ElementNode = Extract<UiNode, { tag: string }>;
export type Props = Record<string, unknown>;

export interface ViewProps {
  node: ElementNode;
  props: Props;
  /** 触发这个标签绑定的处理函数。 */
  fire: (prop: string, value?: unknown) => void;
  /** 是同一层的最后一项。 */
  last?: boolean;
  children: ReactNode;
}

export const text = (v: unknown): string | undefined =>
  typeof v === "string" || typeof v === "number" ? String(v) : undefined;

export function number(v: unknown): number | undefined {
  const n = typeof v === "string" && v.trim() ? Number(v) : v;
  return typeof n === "number" && Number.isFinite(n) ? n : undefined;
}

export const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
export const record = (v: unknown): Props => (typeof v === "object" && v ? (v as Props) : {});

/** 从固定的取值里选，模型写了别的值时用 fallback。 */
export const pick = <T>(map: Record<string, T>, v: unknown, fallback: T): T =>
  typeof v === "string" && Object.hasOwn(map, v) ? map[v] : fallback;

const SPACE: Record<string, number> = { none: 0, xs: 4, sm: 8, md: 12, lg: 16, xl: 24 };

/** `gap={3}` 和 `gap="md"` 都是 12px。 */
export function space(v: unknown): number | undefined {
  const n = number(v);
  return n === undefined
    ? pick<number | undefined>(SPACE, v, undefined)
    : Math.min(Math.max(n, 0), 10) * 4;
}

/** 宽和高：`80` 和 `"80px"` 是像素，`"60%"` 是占外层的比例。 */
export function size(v: unknown): { px?: number; share?: number } | undefined {
  const [, digits, unit] = /^\s*(-?[\d.]+)\s*(px|%)?\s*$/.exec(text(v) ?? "") ?? [];
  const n = number(digits);
  if (n === undefined) return undefined;
  return unit === "%"
    ? { share: Math.min(Math.max(n, 0), 100) }
    : { px: Math.min(Math.max(n, 0), 800) };
}

/** 带上单位的数值，例如 `¥1,200`、`30%`。 */
export function measure(props: Props, v: number): string {
  const shown = Math.abs(v).toLocaleString("zh-CN", { maximumFractionDigits: 2 });
  return `${v < 0 ? "-" : ""}${text(props.prefix) ?? ""}${shown}${text(props.suffix) ?? ""}`;
}

const COLOR: Record<string, string> = {
  secondary: "text-muted",
  tertiary: "text-faint",
  success: "text-ok",
  warning: "text-warn",
  danger: "text-bad",
  info: "text-accent",
  accent: "text-accent",
};
export const color = (v: unknown, fallback = "") => pick(COLOR, v, fallback);

export interface Option {
  label: string;
  value: unknown;
}

export function options(v: unknown): Option[] {
  if (!Array.isArray(v)) return [];
  return v.flatMap((o: unknown) => {
    const { label, value } = (typeof o === "object" && o ? o : { value: o }) as Props;
    const shown = text(label) ?? text(value);
    return shown === undefined ? [] : [{ label: shown, value: value ?? label }];
  });
}
