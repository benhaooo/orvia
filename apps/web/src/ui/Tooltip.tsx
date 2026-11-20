import type { ReactNode } from "react";
import { Tooltip as T } from "radix-ui";

/** Mount once near the root: tooltips share open delays. */
export function TooltipProvider({ children }: { children: ReactNode }) {
  return (
    <T.Provider delayDuration={350} skipDelayDuration={150}>
      {children}
    </T.Provider>
  );
}

/** A short label on hover / keyboard focus, in place of the browser's `title`. The child must accept a ref. */
export function Tooltip({ content, side = "bottom", children }: { content: ReactNode; side?: "top" | "right" | "bottom" | "left"; children: ReactNode }) {
  if (!content) return <>{children}</>;
  return (
    <T.Root>
      <T.Trigger asChild>{children}</T.Trigger>
      <T.Portal>
        <T.Content side={side} sideOffset={6} collisionPadding={8} className="pop z-50 rounded-lg bg-fg px-2 py-1 text-[12px] leading-snug text-panel shadow-float select-none">
          {content}
        </T.Content>
      </T.Portal>
    </T.Root>
  );
}
