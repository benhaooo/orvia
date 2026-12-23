import { useMemo } from "react";

import type { Persona } from "@/features/persona";

import { toBlocks } from "../blocks";
import { useChat } from "../store";
import { Reply } from "./Reply";
import { UserMessage } from "./UserMessage";

export function MessageList({
  conversationId,
  agentName,
  persona,
  onAsk,
}: {
  conversationId: string;
  agentName: string | undefined;
  persona: Persona | undefined;
  /** 图形里的按钮要把一句话放进输入框。 */
  onAsk: (text: string) => void;
}) {
  const timeline = useChat((s) => s.timeline);
  const me = useChat((s) => s.me);
  const blocks = useMemo(() => toBlocks(timeline), [timeline]);

  if (blocks.length === 0)
    return (
      <div className="grid h-full place-items-center text-sm text-faint">发一条消息开始对话</div>
    );
  return (
    // 打开右侧面板后聊天区也会变窄，所以按它自己的宽度排，不看屏幕宽度。
    <div className="@container">
      <div className="mx-auto max-w-[760px] space-y-6 px-4 pt-5 pb-8 @lg:space-y-8 @lg:px-8 @lg:pt-8 @lg:pb-10">
        {blocks.map((b, i) => (
          <div key={b.key} data-message-block>
            {b.kind === "user" ? (
              <UserMessage
                item={b.item}
                mine={!b.item.userId || b.item.userId === me?.id}
                waiting={b.waiting}
              />
            ) : (
              <Reply
                block={b}
                name={agentName}
                persona={persona}
                latest={i === blocks.length - 1}
                conversationId={conversationId}
                onAsk={onAsk}
              />
            )}
          </div>
        ))}
      </div>
    </div>
  );
}
