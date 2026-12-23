import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import type { UiState } from "./types";

interface Entry {
  id: string;
  conversationId: string;
  state: UiState;
  /** 按这些值算出来的界面，写成文字。 */
  shown: string;
  /** 这些值已经随消息告诉过智能体。 */
  sent: boolean;
}

const LIMIT = 50;

interface UiStates {
  /** 按最近改动排序，最新的在最后；超过 LIMIT 时丢掉最早的。 */
  entries: Entry[];
  save: (entry: Omit<Entry, "sent">) => void;
  markSent: (sent: Entry[]) => void;
}

/** 员工在界面上改过的值。存在 sessionStorage：刷新页面后还在，关掉标签页后清除。 */
export const useVisualStates = create<UiStates>()(
  persist(
    (set) => ({
      entries: [],
      save: (entry) =>
        set((s) => ({
          entries: [...s.entries.filter((e) => e.id !== entry.id), { ...entry, sent: false }].slice(
            -LIMIT,
          ),
        })),
      // 按对象比较：发送期间又改过的界面是新的对象，仍算没告诉过。
      markSent: (sent) =>
        set((s) => ({
          entries: s.entries.map((e) => (sent.includes(e) ? { ...e, sent: true } : e)),
        })),
    }),
    { name: "orvia.visual-states", storage: createJSONStorage(() => sessionStorage) },
  ),
);

const MAX_SENT = 10;
const MAX_CHARS = 8000;

/** 会话里改过、但还没告诉智能体的界面。放不下时先保留最近改的；上限要小于后端 `maxUIStates`、`maxUIStateBytes`。 */
export function unsentStates(conversationId: string) {
  const out: Entry[] = [];
  let chars = 0;
  for (const e of useVisualStates.getState().entries.toReversed()) {
    if (e.conversationId !== conversationId || e.sent) continue;
    chars += JSON.stringify(e.state).length + e.shown.length;
    if (chars > MAX_CHARS || out.length === MAX_SENT) break;
    out.unshift(e);
  }
  return out;
}
