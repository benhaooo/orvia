import type { ReactNode } from "react";
import { IconButton } from "@/ui";
import { PanelLeft } from "@/ui/icons";
import { useFrame } from "./AppFrame";

/** Top bar of the main pane: sidebar toggle, title with optional meta (tags), actions on the right. */
export function PaneHeader({ title, meta, actions }: { title: ReactNode; meta?: ReactNode; actions?: ReactNode }) {
  const frame = useFrame();
  return (
    <header className="flex h-[58px] shrink-0 items-center gap-2 border-b border-line px-3 md:px-4">
      <IconButton label="显示/隐藏侧栏" onClick={frame.toggleSidebar}>
        <PanelLeft className="h-[18px] w-[18px]" />
      </IconButton>
      <div className="flex min-w-0 items-center gap-2.5 pl-1">
        <h1 className="truncate text-[15px] font-semibold tracking-tight">{title}</h1>
        {meta}
      </div>
      <div className="ml-auto flex shrink-0 items-center gap-1">{actions}</div>
    </header>
  );
}
