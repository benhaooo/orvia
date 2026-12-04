import { useSyncExternalStore } from "react";

/** A tiny history-API router: the app has a handful of routes and no nested layouts worth a library. */
const listeners = new Set<() => void>();
const notify = () => listeners.forEach((l) => l());
const here = () => location.pathname + location.search;
let shown = here();

/** Asked before leaving the current page (a page with unsaved edits sets it); resolves true to leave. */
let guard: (() => Promise<boolean>) | null = null;
/** A leave question is on screen: further navigation waits for its answer instead of asking again. */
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
  // Back/forward already changed the address: put the page back, and on leaving go back again, so the history
  // ends up as if the guard had not been asked.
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

/** onClick for <a href> that navigates in-app (keeps cmd/ctrl-click opening a new tab). */
export function linkClick(to: string) {
  return (e: React.MouseEvent) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    navigate(to);
  };
}
