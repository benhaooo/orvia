import { useSyncExternalStore } from "react";

const listeners = new Set<() => void>();
const notify = () => listeners.forEach((l) => l());
const here = () => location.pathname + location.search;
let shown = here();

let guard: (() => Promise<boolean>) | null = null;
/** 离开确认弹窗已展示：后续导航等待其结果，避免重复弹窗。 */
let asking = false;

export function setLeaveGuard(g: (() => Promise<boolean>) | null) {
  guard = g;
}

function ask(then: () => void) {
  if (asking || !guard) return;
  asking = true;
  void guard().then((ok) => {
    asking = false;
    if (!ok) return;
    guard = null;
    then();
  });
}

window.addEventListener("popstate", () => {
  if (!guard) {
    shown = here();
    notify();
    return;
  }
  // 前进/后退已改写地址栏：先推回原地址，确认离开后再执行 back，使历史栈状态与未拦截时一致。
  history.pushState(null, "", shown);
  ask(() => history.back());
});

function go(to: string, replace: boolean) {
  if (replace) history.replaceState(null, "", to);
  else history.pushState(null, "", to);
  shown = here();
  notify();
}

export function navigate(to: string, opts: { replace?: boolean } = {}) {
  if (to === here()) return;
  if (!guard) return go(to, !!opts.replace);
  ask(() => go(to, !!opts.replace));
}

export function usePath(): string {
  return useSyncExternalStore(
    (cb) => {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    () => location.pathname,
  );
}

/** 用于 <a href> 的应用内导航点击处理（保留 Cmd/Ctrl 点击新标签页打开的默认行为）。 */
export function linkClick(to: string) {
  return (e: React.MouseEvent) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    navigate(to);
  };
}
