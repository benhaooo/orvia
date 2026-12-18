import { useState } from "react";

import { PixelAvatar, type Persona } from "@/features/persona";
import { IconButton, Markdown, cx } from "@/ui";
import { Check, Copy } from "@/ui/icons";

import { replyText, type Block } from "../blocks";
import { Activity } from "./Activity";
import { useReplyAvatar } from "./avatarState";
import { ConfirmCard } from "./ConfirmCard";
import { DeliveredFiles } from "./Files";

type ReplyBlock = Extract<Block, { kind: "reply" }>;

export function Reply({
  block,
  persona,
  latest,
}: {
  block: ReplyBlock;
  persona: Persona | undefined;
  latest: boolean;
}) {
  const lastText = block.parts.findLast((p) => p.kind === "assistant");
  const showActivity = block.steps.length > 0 || block.live;
  const avatar = useReplyAvatar(block);

  return (
    <div className="group/reply fade-up flex gap-3.5">
      <PixelAvatar
        persona={persona}
        state={avatar.state}
        animate={avatar.animate}
        size={32}
        className="mt-0.5"
      />
      <div className="min-w-0 flex-1 space-y-4 pt-1">
        {showActivity && (
          <Activity
            steps={block.steps}
            live={block.live}
            writing={!!block.writing}
            startedAt={block.startedAt}
            endedAt={block.endedAt}
          />
        )}
        {block.parts.map((p) =>
          p.kind === "assistant" ? (
            <Markdown
              key={p.key}
              className={cx("text-[15.5px]", block.writing && p === lastText && "caret")}
            >
              {p.text}
            </Markdown>
          ) : p.kind === "confirm" ? (
            <ConfirmCard key={p.key} item={p} />
          ) : p.kind === "files" ? (
            <DeliveredFiles key={p.key} files={p.files} />
          ) : (
            <p
              key={p.key}
              className={cx("text-[14px]", p.level === "error" ? "text-bad" : "text-faint")}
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
            <CopyButton text={replyText(block)} />
          </div>
        )}
      </div>
    </div>
  );
}

function CopyButton({ text }: { text: string }) {
  const [done, setDone] = useState(false);
  return (
    <IconButton
      label={done ? "已复制" : "复制回复"}
      className="-ml-1.5 h-7 w-7"
      onClick={() =>
        void navigator.clipboard.writeText(text).then(() => {
          setDone(true);
          setTimeout(() => setDone(false), 1500);
        })
      }
    >
      {done ? <Check className="h-3.5 w-3.5 text-ok" /> : <Copy className="h-3.5 w-3.5" />}
    </IconButton>
  );
}
