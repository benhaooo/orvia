import type { ReactNode } from "react";

export function TabIntro({ children, actions }: { children: ReactNode; actions?: ReactNode }) {
  return (
    <div className="mb-4 flex flex-wrap items-center gap-3">
      <p className="min-w-0 flex-1 text-[13.5px] text-muted">{children}</p>
      {actions}
    </div>
  );
}
