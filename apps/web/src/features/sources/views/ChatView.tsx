import { Avatar } from "@/ui";
import { parseChat } from "../derive";

/** A chat transcript: who said what, when. Consecutive messages of one person are grouped. */
export function ChatView({ text }: { text: string }) {
  const { head, lines } = parseChat(text);
  if (lines.length === 0) return <p className="px-6 py-6 text-sm text-muted">{head}</p>;
  return (
    <div className="px-5 pt-2 pb-6">
      <ol className="space-y-1">
        {lines.map((l, i) => {
          const first = i === 0 || lines[i - 1].name !== l.name;
          return (
            <li key={i} className={first ? "flex gap-3 pt-3" : "flex gap-3"}>
              <div className="w-8 shrink-0">{first && <Avatar name={l.name} className="h-8 w-8 text-[11px]" />}</div>
              <div className="min-w-0 flex-1">
                {first && (
                  <div className="mb-0.5 flex items-baseline gap-2">
                    <span className="text-[13px] font-medium">{l.name}</span>
                    <span className="text-[11px] text-faint tabular-nums">{l.time}</span>
                  </div>
                )}
                <p className="text-[14.5px] leading-relaxed whitespace-pre-wrap text-fg/90">{l.text}</p>
              </div>
            </li>
          );
        })}
      </ol>
    </div>
  );
}
