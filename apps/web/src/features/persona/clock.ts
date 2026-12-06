import { useSyncExternalStore } from "react";

// One 10 fps clock for every animated avatar. It runs only while some avatar is animating, and stands still while
// the page is hidden. Pixel art moves a whole pixel at a time, so 10 frames a second is enough.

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

/** People who asked for less motion get every state as a still pose. */
export const reducedMotion = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;

/** The shared frame counter while `active`, else 0 (and no re-renders). */
export function useTick(active: boolean) {
  const on = active && !reducedMotion;
  return useSyncExternalStore(on ? subscribe : still, on ? now : zero);
}
