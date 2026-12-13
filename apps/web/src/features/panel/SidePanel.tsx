import { FileView } from "@/features/preview";
import { cx, IconButton } from "@/ui";
import { X } from "@/ui/icons";

import { usePanel } from "./store";

// tab 多了会横向滚动。ref 只在 tab 变成当前 tab 时挂上，所以只在切换或新打开时滚到看得见的地方。
const reveal = (el: HTMLDivElement | null) =>
  el?.scrollIntoView({ block: "nearest", inline: "nearest", behavior: "smooth" });

export function SidePanel() {
  const { tabs, active, select, close, toggle } = usePanel();
  const current = tabs.find((t) => t.key === active);
  if (!current) return null;

  return (
    <>
      <header className="flex h-[58px] shrink-0 items-center gap-2 border-b border-line px-3">
        <div role="tablist" className="flex min-w-0 flex-1 gap-1 overflow-x-auto">
          {tabs.map((t) => (
            <div
              key={t.key}
              ref={t.key === active ? reveal : undefined}
              className={cx(
                "group flex max-w-[220px] shrink-0 items-center gap-1 rounded-lg py-1 pr-1 pl-2.5 text-[13px]",
                t.key === active ? "bg-hover text-fg" : "text-muted hover:bg-hover/60",
              )}
            >
              <button
                role="tab"
                aria-selected={t.key === active}
                onClick={() => select(t.key)}
                className="min-w-0 truncate"
              >
                {t.title}
              </button>
              <button
                onClick={() => close(t.key)}
                className="rounded p-0.5 text-faint hover:bg-line hover:text-fg"
                aria-label={`关闭 ${t.title}`}
              >
                <X className="h-3 w-3" />
              </button>
            </div>
          ))}
        </div>
        <IconButton label="收起面板" onClick={() => toggle()}>
          <X className="h-4 w-4" />
        </IconButton>
      </header>
      <FileView key={current.key} file={current.file} />
    </>
  );
}
