import { useMemo, useState } from "react";
import { sourceOf, type Source } from "@/features/sources";
import { PixelAvatar, type Persona } from "@/features/persona";
import { IconButton, Markdown, cx } from "@/ui";
import { Check, Copy } from "@/ui/icons";
import { replyText, type Block } from "../blocks";
import { Activity } from "./Activity";
import { useReplyAvatar } from "./avatarState";
import { ConfirmCard } from "./ConfirmCard";
import { DeliveredFiles } from "./Files";
import { SourcesCard } from "./SourcesCard";

type ReplyBlock = Extract<Block, { kind: "reply" }>;

/** The agent's reply: the folded work, the answer, confirmations, what it drew on, and a copy button. */
export function Reply({ block, persona, conversationId }: { block: ReplyBlock; persona: Persona | undefined; conversationId: string }) {
  const sources = useMemo(
    () => block.tools.map((t) => sourceOf(t, conversationId)).filter((s): s is Source => !!s),
    [block.tools, conversationId],
  );
  const lastText = block.parts.findLast((p) => p.kind === "assistant");
  const showActivity = block.tools.length > 0 || block.live;
  const avatar = useReplyAvatar(block);

  return (
    <div className="fade-up flex gap-3.5">
      <PixelAvatar persona={persona} state={avatar.state} animate={avatar.animate} size={32} className="mt-0.5" />
      <div className="min-w-0 flex-1 space-y-4 pt-1">
        {showActivity && <Activity tools={block.tools} live={block.live} writing={!!block.writing} startedAt={block.startedAt} endedAt={block.endedAt} />}
        {block.parts.map((p) =>
          p.kind === "assistant" ? (
            <Markdown key={p.key} className={cx("text-[15.5px]", block.writing && p === lastText && "caret")}>
              {p.text}
            </Markdown>
          ) : p.kind === "confirm" ? (
            <ConfirmCard key={p.key} item={p} />
          ) : p.kind === "files" ? (
            <DeliveredFiles key={p.key} files={p.files} />
          ) : (
            <p key={p.key} className={cx("text-[14px]", p.level === "error" ? "text-bad" : "text-faint")}>
              {p.text}
            </p>
          ),
        )}
        {sources.length > 0 && !block.live && <SourcesCard sources={sources} />}
        {!block.live && lastText && <CopyButton text={replyText(block)} />}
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
