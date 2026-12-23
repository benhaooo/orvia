import { useState } from "react";

import { splitReply, Visual, visualText } from "@/features/visuals";
import { IconButton, Markdown, cx } from "@/ui";
import { Check, Copy } from "@/ui/icons";

import { replyText, visualCount, visualId, type ReplyBlock } from "../blocks";
import { Activity } from "./Activity";
import { ConfirmCard } from "./ConfirmCard";
import { DeliveredFiles } from "./Files";
import { useSteadyText } from "./steadyText";

export function Reply({
  block,
  latest,
  conversationId,
  onAsk,
}: {
  block: ReplyBlock;
  latest: boolean;
  conversationId: string;
  onAsk: (text: string) => void;
}) {
  const lastText = block.parts.findLast((p) => p.kind === "assistant");
  const showActivity = block.steps.length > 0 || block.live;

  return (
    <div className="group/reply fade-up space-y-4 @max-lg:space-y-3">
      {showActivity && (
        <Activity
          steps={block.steps}
          live={block.live}
          writing={!!block.writing}
          startedAt={block.startedAt}
          endedAt={block.endedAt}
        />
      )}
      {block.parts.map((p, i) =>
        p.kind === "assistant" ? (
          <Answer
            key={p.key}
            text={p.text}
            writing={!!block.writing && p === lastText}
            visualId={(n) =>
              visualId(
                block,
                block.parts.slice(0, i).reduce((sum, q) => sum + visualCount(q), n),
              )
            }
            conversationId={conversationId}
            onAsk={onAsk}
          />
        ) : p.kind === "confirm" ? (
          <ConfirmCard key={p.key} item={p} />
        ) : p.kind === "files" ? (
          <DeliveredFiles key={p.key} files={p.files} />
        ) : (
          <p
            key={p.key}
            className={cx(
              "text-[14px] wrap-anywhere",
              p.level === "error" ? "text-bad" : "text-faint",
            )}
          >
            {p.text}
          </p>
        ),
      )}
      {!block.live && lastText && (
        // 有鼠标时只在悬停或最新一条回复上显示；触屏没有悬停，始终显示
        <div
          className={cx(
            "-mt-1 flex items-center gap-0.5 transition-opacity",
            !latest &&
              "group-hover/reply:opacity-100 focus-within:opacity-100 [@media(hover:hover)]:opacity-0",
          )}
        >
          <CopyButton text={() => replyText(block, visualText)} />
        </div>
      )}
    </div>
  );
}

/** 一段回答：文字和图形按写出的顺序排列。 */
function Answer({
  text: received,
  writing: receiving,
  visualId: idOf,
  conversationId,
  onAsk,
}: {
  text: string;
  writing: boolean;
  /** 这段回答里第 n 个可视化内容的 id。 */
  visualId: (n: number) => string;
  conversationId: string;
  onAsk: (text: string) => void;
}) {
  const text = useSteadyText(received, receiving);
  // 收完了但还没显示完，也算在写。
  const writing = receiving || text.length < received.length;
  const segments = splitReply(text);
  return segments.map((s, i) => {
    if (s.kind === "ui") {
      const id = idOf(segments.slice(0, i).filter((q) => q.kind === "ui").length);
      return (
        <Visual
          key={id}
          id={id}
          conversationId={conversationId}
          source={s.source}
          // 最后一段后面可能还会接着写同一个界面，写完整条回复前都算没写完。
          live={writing && (!s.closed || i === segments.length - 1)}
          open={!s.closed}
          onAsk={onAsk}
        />
      );
    }
    return (
      <Markdown
        // oxlint-disable-next-line react/no-array-index-key -- 回答只会在末尾增加，前面各段的位置不变
        key={i}
        className="text-[15.5px]"
        live={writing}
      >
        {s.text}
      </Markdown>
    );
  });
}

function CopyButton({ text }: { text: () => string }) {
  const [done, setDone] = useState(false);
  return (
    <IconButton
      label={done ? "已复制" : "复制回复"}
      className="-ml-1.5 h-7 w-7"
      onClick={() =>
        void navigator.clipboard.writeText(text()).then(() => {
          setDone(true);
          setTimeout(() => setDone(false), 1500);
        })
      }
    >
      {done ? <Check className="h-3.5 w-3.5 text-ok" /> : <Copy className="h-3.5 w-3.5" />}
    </IconButton>
  );
}
