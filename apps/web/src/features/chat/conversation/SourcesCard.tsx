import { useSources, type Source } from "@/features/sources";
import { cx } from "@/ui";
import { Chevron, Doc, Message, Search } from "@/ui/icons";

const ICON = { doc: Doc, chat: Message, search: Search };

/** What the reply drew on, as a compact list; each row opens in the side panel. */
export function SourcesCard({ sources }: { sources: Source[] }) {
  const { show, active } = useSources();
  return (
    <div className="overflow-hidden rounded-2xl border border-line">
      <div className="border-b border-line px-4 py-2.5 text-[14px] font-medium">参考了 {sources.length} 份资料</div>
      <ul className="divide-y divide-line">
        {sources.map((s) => {
          const Icon = ICON[s.kind];
          return (
            <li key={s.key}>
              <button onClick={() => show(s)} className={cx("group flex w-full items-center gap-3 px-4 py-2.5 text-left hover:bg-sunken/60", active === s.key && "bg-sunken/60")}>
                <Icon className="h-4 w-4 shrink-0 text-faint" />
                <span className="min-w-0 flex-1 truncate font-mono text-[13.5px] text-accent underline decoration-accent/30 underline-offset-[3px] group-hover:decoration-accent">
                  {s.title}
                </span>
                <span className="shrink-0 text-[12.5px] text-faint">{s.meta}</span>
                <Chevron className="h-3.5 w-3.5 shrink-0 text-faint" />
              </button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
