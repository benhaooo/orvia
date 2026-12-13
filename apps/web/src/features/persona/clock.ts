import { useSyncExternalStore } from "react";

// 所有动态头像共享同一个 10 fps 时钟：仅在存在动画订阅时启动，页面不可见时暂停推进。
// 像素画每次至少移动整像素，10 帧/秒已足够流畅。

let tick = 0;
let timer: ReturnType<typeof setInterval> | null = null;
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  timer ??= setInterval(() => {
    if (document.hidden) return;
    tick++;
    for (const l of listeners) l();
  }, 100);
  return () => {
    listeners.delete(listener);
    if (!listeners.size && timer) {
      clearInterval(timer);
      timer = null;
    }
  };
}

const still = () => () => {};
const now = () => tick;
const zero = () => 0;

export const reducedMotion =
  typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;

export function useTick(active: boolean) {
  const on = active && !reducedMotion;
  return useSyncExternalStore(on ? subscribe : still, on ? now : zero);
}
