import { useState } from "react";

import { PixelAvatar, type Persona } from "@/features/persona";
import { splitReply, Visual, visualText } from "@/features/visuals";
import { IconButton, Markdown, cx } from "@/ui";
import { Check, Copy } from "@/ui/icons";

import { replyText, visualCount, visualId, type Block } from "../blocks";
import { Activity } from "./Activity";
import { useReplyAvatar } from "./avatarState";
import { ConfirmCard } from "./ConfirmCard";
import { DeliveredFiles } from "./Files";

type ReplyBlock = Extract<Block, { kind: "reply" }>;

/** 聊天区窄时头像挪到正文上面，和这一行并排，正文用满整行。 */
const BESIDE_AVATAR = "@max-lg:min-h-8 @max-lg:pl-10.5";

export function Reply({
  block,
  name,
  persona,
  latest,
  conversationId,
  onAsk,
}: {
  block: ReplyBlock;
  /** 智能体的名字。 */
  name: string | undefined;
  persona: Persona | undefined;
  latest: boolean;
  conversationId: string;
  onAsk: (text: string) => void;
}) {
  const lastText = block.parts.findLast((p) => p.kind === "assistant");
  const showActivity = block.steps.length > 0 || block.live;
  const avatar = useReplyAvatar(block);

  return (
    <div className="group/reply fade-up relative flex gap-3.5">
      <PixelAvatar
        persona={persona}
        state={avatar.state}
        animate={avatar.animate}
        size={32}
        className="mt-0.5 @max-lg:absolute @max-lg:mt-0"
      />
      <div className="min-w-0 flex-1 space-y-4 pt-1 @max-lg:space-y-3 @max-lg:pt-0">
        {showActivity ? (
          <Activity
            className={BESIDE_AVATAR}
            steps={block.steps}
            live={block.live}
            writing={!!block.writing}
            startedAt={block.startedAt}
            endedAt={block.endedAt}
          />
        ) : (
          // 没有处理过程时头像旁边写名字，不然那一行只有一个头像。
          <p
            className={cx("hidden items-center text-[14px] text-faint @max-lg:flex", BESIDE_AVATAR)}
          >
            {name}
          </p>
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
    </div>
  );
}

/** 一段回答：文字和图形按写出的顺序排列。 */
function Answer({
  text,
  writing,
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
  const segments = splitReply(text);
  let count = 0;
  return segments.map((s, i) => {
    if (s.kind === "ui") {
      const id = idOf(count++);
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
        className={cx("text-[15.5px]", writing && i === segments.length - 1 && "caret")}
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
