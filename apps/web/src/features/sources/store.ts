import { create } from "zustand";
import type { Source } from "./types";

interface SourcesState {
  /** Open tabs, in the order they were opened. */
  tabs: Source[];
  active: string | null;
  show(s: Source): void;
  select(key: string): void;
  close(key: string): void;
  closeAll(): void;
}

export const useSources = create<SourcesState>((set) => ({
  tabs: [],
  active: null,

  show(s) {
    set((st) => ({ tabs: st.tabs.some((t) => t.key === s.key) ? st.tabs : [...st.tabs, s], active: s.key }));
  },

  select(key) {
    set({ active: key });
  },

  close(key) {
    set((st) => {
      const tabs = st.tabs.filter((t) => t.key !== key);
      return { tabs, active: st.active === key ? (tabs.at(-1)?.key ?? null) : st.active };
    });
  },

  closeAll() {
    set({ tabs: [], active: null });
  },
}));
