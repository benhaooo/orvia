import { useMemo } from "react";

import type { Persona } from "@/features/persona";

import { toBlocks } from "../blocks";
import { useChat } from "../store";
import { Reply } from "./Reply";
import { UserMessage } from "./UserMessage";

export function MessageList({ persona }: { persona: Persona | undefined }) {
  const timeline = useChat((s) => s.timeline);
  const me = useChat((s) => s.me);
  const blocks = useMemo(() => toBlocks(timeline), [timeline]);

  if (blocks.length === 0)
    return (
      <div className="grid h-full place-items-center text-sm text-faint">发一条消息开始对话</div>
    );
  return (
    <div className="mx-auto max-w-[760px] space-y-8 px-5 pt-8 pb-10 md:px-8">
      {blocks.map((b, i) => (
        <div key={b.key} data-message-block>
          {b.kind === "user" ? (
            <UserMessage
              item={b.item}
              mine={!b.item.userId || b.item.userId === me?.id}
              waiting={b.waiting}
            />
          ) : (
            <Reply block={b} persona={persona} latest={i === blocks.length - 1} />
          )}
        </div>
      ))}
    </div>
  );
}
