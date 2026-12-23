import type { ReactNode } from "react";

import { cx } from "@/ui";

import { useFrame } from "./AppFrame";
import { SidebarToggle } from "./SidebarToggle";

/**
 * 没有整条顶栏的页面，内容铺满整个区域，在顶边渐隐。对话页用。
 *
 * 内容居中、最宽 760px。区域够宽时，按钮放在两侧的空白里；不够宽时会压住内容，所以留一条顶栏。
 * 标题也要放进左侧空白时，需要更宽才放得下。
 *
 * 内容开头要留出 `--head`，否则一开始就会被盖淡。顶边正中留给会话页悬浮的头像，标题只用左半边。
 */
export function FullBleedPane({
  title,
  titleInSidebar = false,
  meta,
  status,
  actions,
  children,
}: {
  title?: ReactNode;
  /** 侧栏里已经标出当前这一项：侧栏开着、区域也够宽时，不再重复显示标题。 */
  titleInSidebar?: boolean;
  /** 跟着标题一起显示或隐藏；太窄时先让位给标题。 */
  meta?: ReactNode;
  /** 始终显示，例如连接状态。 */
  status?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
}) {
  const { collapsed } = useFrame();
  const buttonsOnly = !title || (titleInSidebar && !collapsed);
  return (
    <div className="@container min-h-0 flex-1">
      <div
        className={cx(
          "relative h-full [--head:80px]",
          buttonsOnly ? "@min-[880px]:[--head:40px]" : "@min-[1080px]:[--head:40px]",
        )}
      >
        {/* 渐变右侧让出滚动条的宽度（见 index.css），否则滚动条也会被盖淡。 */}
        <header
          className={cx(
            "absolute inset-x-0 top-0 z-10 flex h-[58px] items-center gap-2 px-3 *:pointer-events-auto before:pointer-events-none before:absolute before:top-0 before:right-2.5 before:left-0 before:-z-10 before:h-(--head) before:fade-down md:px-4",
            // 留着整条顶栏时要挡住点击，免得点到下面看不见的链接。
            buttonsOnly ? "@min-[880px]:pointer-events-none" : "@min-[1080px]:pointer-events-none",
          )}
        >
          <SidebarToggle />
          {title && (
            <div
              className={cx(
                "flex max-w-[calc(50cqw-90px)] min-w-0 items-center gap-2.5 pl-1",
                buttonsOnly
                  ? "@min-[880px]:hidden"
                  : "@min-[1080px]:max-w-[calc((100cqw-770px)/2-42px)]",
              )}
            >
              <h1 className="truncate text-[15px] font-semibold tracking-tight">{title}</h1>
              {meta && <span className="hidden shrink-0 @lg:block">{meta}</span>}
            </div>
          )}
          <div className="ml-auto flex shrink-0 items-center gap-1">
            {status}
            {actions}
          </div>
        </header>
        {children}
      </div>
    </div>
  );
}
