import { useEffect, useState } from "react";

import type { Tone } from "./types";

export interface Theme {
  dark: boolean;
  bg: string;
  panel: string;
  sunken: string;
  line: string;
  lineStrong: string;
  fg: string;
  muted: string;
  faint: string;
  accent: string;
  accentSoft: string;
  ok: string;
  bad: string;
}

const DARK = "(prefers-color-scheme: dark)";

export function readTheme(): Theme {
  const cs = getComputedStyle(document.documentElement);
  const v = (name: string) => cs.getPropertyValue(name).trim();
  return {
    dark: window.matchMedia(DARK).matches,
    bg: v("--bg"),
    panel: v("--panel"),
    sunken: v("--sunken"),
    line: v("--line"),
    lineStrong: v("--line-strong"),
    fg: v("--fg"),
    muted: v("--muted"),
    faint: v("--faint"),
    accent: v("--accent"),
    accentSoft: v("--accent-soft"),
    ok: v("--ok"),
    bad: v("--bad"),
  };
}

export function useTheme(): Theme {
  const [theme, setTheme] = useState(readTheme);
  useEffect(() => {
    const mq = window.matchMedia(DARK);
    const on = () => setTheme(readTheme());
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);
  return theme;
}

export const toneColor = (t: Theme, tone: Tone) =>
  ({ request: t.fg, call: t.accent, reply: t.ok, error: t.bad })[tone];

const cache = new Map<string, [number, number, number]>();
export function rgba(hex: string, a: number) {
  let rgb = cache.get(hex);
  if (!rgb) {
    const n = parseInt(hex.replace("#", "").slice(0, 6), 16);
    rgb = [(n >> 16) & 255, (n >> 8) & 255, n & 255];
    cache.set(hex, rgb);
  }
  return `rgba(${rgb[0]},${rgb[1]},${rgb[2]},${Math.max(0, Math.min(1, a))})`;
}
