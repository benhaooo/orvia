import { Tooltip as T } from "radix-ui";
import type { ReactNode } from "react";

export function TooltipProvider({ children }: { children: ReactNode }) {
  return (
    <T.Provider delayDuration={350} skipDelayDuration={150}>
      {children}
    </T.Provider>
  );
}

/** 悬停或键盘聚焦时显示的简短提示，用于替代浏览器原生 title。子节点必须支持透传 ref。 */
export function Tooltip({
  content,
  side = "bottom",
  children,
}: {
  content: ReactNode;
  side?: "top" | "right" | "bottom" | "left";
  children: ReactNode;
}) {
  if (!content) return <>{children}</>;
  return (
    <T.Root>
      <T.Trigger asChild>{children}</T.Trigger>
      <T.Portal>
        <T.Content
          side={side}
          sideOffset={6}
          collisionPadding={8}
          className="pop z-50 rounded-lg bg-fg px-2 py-1 text-[12px] leading-snug text-panel shadow-float select-none"
        >
          {content}
        </T.Content>
      </T.Portal>
    </T.Root>
  );
}
