import type { ReactNode } from "react";
import { useStoredState } from "@/lib/storage";
import { cx } from "@/ui";
import { Chevron, Folder } from "@/ui/icons";

/** A collapsible group in the sidebar (飞书群聊, 定时任务 …); remembers whether it is open. */
export function Section({ id, title, count, children }: { id: string; title: string; count: number; children: ReactNode }) {
  const [open, setOpen] = useStoredState(`orvia.section.${id}`, true);
  return (
    <div>
      <button onClick={() => setOpen(!open)} className="flex w-full items-center gap-2 rounded-lg px-2 py-[7px] text-[14px] text-fg/85 hover:bg-hover/70">
        <Chevron className={cx("h-3.5 w-3.5 shrink-0 text-faint transition", open && "rotate-90")} />
        <Folder className="h-4 w-4 shrink-0 text-muted" />
        <span className="flex-1 text-left">{title}</span>
        <span className="text-[12px] text-faint tabular-nums">{count}</span>
      </button>
      {open && <div className="mt-0.5 space-y-px">{children}</div>}
    </div>
  );
}

export function SidebarLabel({ children }: { children: ReactNode }) {
  return <div className="px-3 pt-5 pb-1.5 text-[12px] font-medium tracking-[0.08em] text-faint">{children}</div>;
}
