import { fileUrl } from "@/features/preview";
import { fmtTime } from "@/lib/format";
import { Avatar } from "@/ui";
import { Paperclip } from "@/ui/icons";

import type { UserItem } from "../blocks";
import { fileSize } from "./Files";

const CHIP =
  "flex max-w-[260px] items-center gap-1.5 rounded-lg border border-line px-2.5 py-1 text-[13px]";

function Attached({ files, end }: { files: NonNullable<UserItem["files"]>; end?: boolean }) {
  return (
    <div className={`mt-1.5 flex flex-wrap gap-1.5 ${end ? "justify-end" : ""}`}>
      {files.map((f) => {
        const name = (
          <>
            <Paperclip className="h-3.5 w-3.5 shrink-0 text-faint" />
            <span className="truncate">{f.name}</span>
          </>
        );
        if (!f.fileId)
          return (
            <span key={f.name} className={CHIP}>
              {name}
            </span>
          );
        return (
          <a
            key={f.fileId}
            href={fileUrl(f.fileId)}
            download={f.name}
            className={`${CHIP} hover:bg-hover`}
          >
            {name}
            <span className="shrink-0 text-faint">{fileSize(f.size ?? 0)}</span>
          </a>
        );
      })}
    </div>
  );
}

const WAITING = "待处理";

export function UserMessage({
  item,
  mine,
  waiting,
}: {
  item: UserItem;
  mine: boolean;
  waiting?: boolean;
}) {
  // 不是员工自己说的话，只留一行小字说明为什么又开始回复。
  if (item.via === "authorization")
    return <div className="fade-up text-center text-[12px] text-faint">已授权，继续回答</div>;
  if (!mine) {
    return (
      // 聊天区窄时头像和名字同一行，消息用满整行。
      <div className="fade-up grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 @max-lg:gap-x-2">
        <Avatar
          name={item.name}
          className="row-span-2 h-8 w-8 text-[11px] @max-lg:row-span-1 @max-lg:h-6 @max-lg:w-6 @max-lg:text-[10px]"
        />
        <div className="self-center text-[13px] text-faint">{item.name}</div>
        <div className="max-w-[80%] min-w-0 justify-self-start @max-lg:col-span-2 @max-lg:max-w-[90%]">
          {item.text && (
            <div className="rounded-[20px] rounded-tl-md border border-line px-4 py-2.5 text-[15.5px] leading-relaxed wrap-anywhere whitespace-pre-wrap">
              {item.text}
            </div>
          )}
          {item.files?.length ? <Attached files={item.files} /> : null}
          {waiting && <div className="mt-1.5 ml-2 text-[12px] text-faint">{WAITING}</div>}
        </div>
      </div>
    );
  }
  const note = waiting
    ? WAITING
    : item.via === "feishu"
      ? "在飞书里发送"
      : item.via === "schedule"
        ? `定时运行 · ${fmtTime(item.at)}`
        : null;
  return (
    <div className="fade-up flex flex-col items-end">
      {item.text && (
        <div className="max-w-[80%] rounded-[22px] bg-sunken px-5 py-3 text-[15.5px] leading-relaxed wrap-anywhere whitespace-pre-wrap @max-lg:max-w-[88%] @max-lg:px-4 @max-lg:py-2.5">
          {item.text}
        </div>
      )}
      {item.files?.length ? <Attached files={item.files} end /> : null}
      {note && <div className="mt-1.5 mr-2 text-[12px] text-faint">{note}</div>}
    </div>
  );
}
