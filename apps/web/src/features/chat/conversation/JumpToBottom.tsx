import { useState } from "react";

import { cx } from "@/ui";
import { ArrowDown } from "@/ui/icons";

import { useChat } from "../store";

/**
 * 离开底部时浮在输入框上方的圆形按钮，不用文字，靠按钮本身表示状态：
 * 回复进行中时边框上有一段弧线在转；离开后收到过新事件时右上角亮一个提示点。
 */
export function JumpToBottom({ away, onJump }: { away: boolean; onJump: () => void }) {
  const timeline = useChat((s) => s.timeline);
  // 离开底部那一刻的事件游标；之后游标前进说明下方有新内容
  const [leftAt, setLeftAt] = useState<number | null>(null);
  if (away && leftAt === null) setLeftAt(timeline.lastId);
  if (!away && leftAt !== null) setLeftAt(null);

  const live = timeline.open.some((r) => timeline.runs[r]?.start && !timeline.runs[r]?.end);
  const fresh = !live && leftAt !== null && timeline.lastId > leftAt;

  return (
    <button
      type="button"
      aria-label={live ? "正在回复，回到底部" : fresh ? "有新消息，回到底部" : "回到底部"}
      aria-hidden={!away}
      tabIndex={away ? 0 : -1}
      onClick={onJump}
      className={cx(
        "absolute bottom-full left-1/2 mb-2 grid h-9 w-9 -translate-x-1/2 place-items-center rounded-full border border-line bg-panel/85 text-muted shadow-float backdrop-blur-md transition duration-200 ease-out hover:text-fg",
        away ? "pointer-events-auto translate-y-0 opacity-100" : "translate-y-2 opacity-0",
      )}
    >
      <ArrowDown className="h-4 w-4" />
      {live && (
        <span className="absolute -inset-px animate-spin rounded-full border-[1.5px] border-transparent border-t-accent [animation-duration:1.2s] motion-reduce:animate-none" />
      )}
      {fresh && (
        <span className="absolute -top-0.5 -right-0.5 h-2.5 w-2.5 animate-[pop-in_0.2s_ease-out] rounded-full bg-accent ring-2 ring-panel" />
      )}
    </button>
  );
}
