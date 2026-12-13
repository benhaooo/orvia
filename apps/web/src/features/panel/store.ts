import { create } from "zustand";

import type { PreviewFile } from "@/features/preview";

import type { PanelTab } from "./types";

interface PanelState {
  tabs: PanelTab[];
  active: string | null;
  /** 收起时为 false：面板不显示，但 tab 都还在，展开后回到原来的 tab */
  open: boolean;
  /** 打开一个 tab（已打开的直接切过去）；面板随之展开 */
  show: (tab: PanelTab) => void;
  /** 一次打开多个 tab，停在第一个 */
  showAll: (tabs: PanelTab[]) => void;
  select: (key: string) => void;
  close: (key: string) => void;
  /** 展开或收起面板（没有 tab 时不做什么） */
  toggle: () => void;
  /** 清空所有 tab（换会话时用） */
  clear: () => void;
}

export const panelVisible = (st: PanelState) => st.open && st.tabs.length > 0;

export const usePanel = create<PanelState>((set, get) => ({
  tabs: [],
  active: null,
  open: false,

  show(tab) {
    get().showAll([tab]);
  },

  showAll(tabs) {
    if (tabs.length === 0) return;
    set((st) => ({
      tabs: [...st.tabs, ...tabs.filter((t) => !st.tabs.some((o) => o.key === t.key))],
      active: tabs[0].key,
      open: true,
    }));
  },

  select(key) {
    set({ active: key });
  },

  close(key) {
    set((st) => {
      const tabs = st.tabs.filter((t) => t.key !== key);
      return {
        tabs,
        active: st.active === key ? (tabs.at(-1)?.key ?? null) : st.active,
        open: st.open && tabs.length > 0,
      };
    });
  },

  toggle() {
    const st = get();
    if (st.tabs.length > 0) set({ open: !st.open });
  },

  clear() {
    set({ tabs: [], active: null, open: false });
  },
}));

export const fileTab = (file: PreviewFile, title = file.name): PanelTab => ({
  key: `file:${file.id}`,
  title,
  file,
});
