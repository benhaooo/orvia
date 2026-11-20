import { Avatar } from "@/ui";
import { fmtTime } from "@/lib/format";
import type { UserItem } from "../blocks";

/** A message from a person: mine on the right; someone else's (in a Feishu group) on the left with their name. */
export function UserMessage({ item, mine }: { item: UserItem; mine: boolean }) {
  if (!mine) {
    return (
      <div className="fade-up flex gap-3">
        <Avatar name={item.name} className="h-8 w-8 text-[11px]" />
        <div className="max-w-[80%] min-w-0">
          <div className="mb-1 text-[13px] text-faint">{item.name}</div>
          <div className="rounded-[20px] rounded-tl-md border border-line px-4 py-2.5 text-[15.5px] leading-relaxed whitespace-pre-wrap">{item.text}</div>
        </div>
      </div>
    );
  }
  const note = item.via === "feishu" ? "在飞书里发送" : item.via === "scheduled" ? `定时运行 · ${fmtTime(item.at)}` : null;
  return (
    <div className="fade-up flex flex-col items-end">
      <div className="max-w-[80%] rounded-[22px] bg-sunken px-5 py-3 text-[15.5px] leading-relaxed whitespace-pre-wrap">{item.text}</div>
      {note && <div className="mt-1.5 mr-2 text-[12px] text-faint">{note}</div>}
    </div>
  );
}
