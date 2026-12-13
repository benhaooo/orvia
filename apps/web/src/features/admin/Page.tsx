import type { ReactNode } from "react";

import { PaneHeader } from "@/layout/PaneHeader";

export function Page({
  title,
  desc,
  actions,
  children,
}: {
  title: string;
  desc?: string;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return (
    <>
      <PaneHeader title={title} actions={actions} />
      <div className="page-scroll min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-6xl px-5 py-7 md:px-8">
          {desc && <p className="mb-6 text-[14px] text-muted">{desc}</p>}
          {children}
        </div>
      </div>
    </>
  );
}
