import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import { useStoredState } from "@/lib/storage";
import { cx } from "@/ui";

interface Frame {
  /** 桌面上侧栏是否收起；手机上侧栏是抽屉，不看这个值。 */
  collapsed: boolean;
  toggleSidebar: () => void;
  closeDrawer: () => void;
}

const FrameContext = createContext<Frame>({
  collapsed: false,
  toggleSidebar() {},
  closeDrawer() {},
});
export const useFrame = () => useContext(FrameContext);

const isPhone = () => window.matchMedia("(max-width: 767px)").matches;
/** 右侧面板能不能和主区域并排；窗口再窄时（下面的 `max-lg`）面板会全屏盖住主区域。 */
export const asideFits = () => window.matchMedia("(min-width: 1024px)").matches;

export function AppFrame({
  rail,
  sidebar,
  aside,
  children,
}: {
  rail: ReactNode;
  sidebar: ReactNode;
  aside?: ReactNode;
  children: ReactNode;
}) {
  const [collapsed, setCollapsed] = useStoredState("orvia.sidebarCollapsed", false);
  const [drawer, setDrawer] = useState(false);

  useEffect(() => {
    const close = () => !isPhone() && setDrawer(false);
    window.addEventListener("resize", close);
    return () => window.removeEventListener("resize", close);
  }, []);

  useEffect(() => {
    if (!drawer) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setDrawer(false);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [drawer]);

  const frame = useMemo<Frame>(
    () => ({
      collapsed,
      toggleSidebar: () => (isPhone() ? setDrawer(true) : setCollapsed(!collapsed)),
      closeDrawer: () => setDrawer(false),
    }),
    [collapsed, setCollapsed],
  );

  return (
    <FrameContext.Provider value={frame}>
      <div className="flex h-full overflow-hidden bg-canvas">
        <div className="hidden md:flex">{rail}</div>
        <div className="flex min-w-0 flex-1 md:py-2 md:pr-2">
          <div className="relative flex min-w-0 flex-1 overflow-hidden bg-panel md:rounded-2xl md:border md:border-line md:shadow-soft">
            <aside
              className={cx(
                "z-30 flex w-[min(320px,86vw)] shrink-0 flex-col border-r border-line bg-bg md:w-[288px]",
                "max-md:fixed max-md:inset-y-0 max-md:left-0 max-md:transition-transform",
                drawer ? "max-md:translate-x-0" : "max-md:-translate-x-full",
                collapsed && "md:hidden",
              )}
            >
              {sidebar}
            </aside>
            {drawer && (
              <div
                role="presentation"
                className="fixed inset-0 z-20 bg-black/30 md:hidden"
                onClick={() => setDrawer(false)}
              />
            )}
            <main className="flex min-w-0 flex-1 flex-col">{children}</main>
            {aside && (
              <aside className="slide-in-right flex flex-col border-line bg-panel max-lg:fixed max-lg:inset-0 max-lg:z-40 lg:w-[min(720px,50%)] lg:shrink-0 lg:border-l">
                {aside}
              </aside>
            )}
          </div>
        </div>
      </div>
    </FrameContext.Provider>
  );
}
