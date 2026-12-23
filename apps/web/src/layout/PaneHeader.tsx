import type { ReactNode } from "react";

import { SidebarToggle } from "./SidebarToggle";

export function PaneHeader({
  title,
  meta,
  actions,
}: {
  title: ReactNode;
  meta?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <header className="flex h-[58px] shrink-0 items-center gap-2 border-b border-line px-3 md:px-4">
      <SidebarToggle />
      <div className="flex min-w-0 items-center gap-2.5 pl-1">
        <h1 className="truncate text-[15px] font-semibold tracking-tight">{title}</h1>
        {meta}
      </div>
      <div className="ml-auto flex shrink-0 items-center gap-1">{actions}</div>
    </header>
  );
}
