import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { panelVisible, usePanel } from "@/features/panel";
import { FullBleedPane } from "@/layout/FullBleedPane";
import { Badge, Button, cx, IconButton, Loading } from "@/ui";
import { Folder, PanelRight } from "@/ui/icons";

import { useConversationFiles, useConversations, useCurrentAgent } from "../api";
import { toBlocks } from "../blocks";
import { Composer, type ComposerHandle } from "../composer/Composer";
import { convTitle, KIND_LABEL } from "../labels";
import { useChat } from "../store";
import { canStop } from "../timeline";
import { FilesSheet } from "./Files";
import { FloatingAvatar } from "./FloatingAvatar";
import { useFollowBottom } from "./followBottom";
import { JumpToBottom } from "./JumpToBottom";
import { MessageList } from "./MessageList";

/** 一个会话一个实例：换会话时由调用方用 key 重新挂载。 */
export function ConversationView({ id }: { id: string }) {
  const { timeline, ready, connected, send, stop, me, hasMore, loadingMore, loadMore } = useChat();
  const { data: conversations = [], isSuccess: listed } = useConversations();
  const conv = conversations.find((c) => c.id === id);
  const { agents, agent, loaded } = useCurrentAgent();
  // 刚从首页发起的会话还没进列表，它用的就是当前智能体。
  const owner = conv ? agents.find((a) => a.id === conv.agentId) : listed ? agent : undefined;
  // 侧栏只列当前智能体的会话；飞书和定时任务的分组可能折叠着，所以不算。
  const inSidebar = !conv || !agent || (conv.kind === "web" && conv.agentId === agent.id);
  const blocks = useMemo(() => toBlocks(timeline), [timeline]);
  // 群聊里别人取消的消息排在正在进行的回复后面，所以先找正在进行的。
  const replies = blocks.filter((b) => b.kind === "reply");
  const latest = replies.findLast((b) => b.live) ?? replies.at(-1);
  const running = canStop(timeline, me?.id);
  const { tabs, toggle, clear } = usePanel();
  const panelOpen = usePanel(panelVisible);
  const { data: files = [] } = useConversationFiles(id);
  const [filesOpen, setFilesOpen] = useState(false);

  useEffect(() => clear, [clear]);

  const composer = useRef<ComposerHandle>(null);
  const ask = useCallback((text: string) => composer.current?.fill(text), []);

  const { scrollerRef, contentRef, dockRef, onScroll, toBottom, jump, keepPosition, away } =
    useFollowBottom();

  const target =
    conv?.kind === "feishu_group"
      ? `会发到飞书群「${conv.title ?? ""}」，群里所有人都能看到`
      : conv?.kind === "feishu_p2p"
        ? "会同步发到你和机器人的飞书单聊"
        : null;

  return (
    <FullBleedPane
      title={conv ? convTitle(conv) : "新对话"}
      titleInSidebar={inSidebar}
      meta={conv && conv.kind !== "web" && <Badge>{KIND_LABEL[conv.kind]}</Badge>}
      status={
        !connected && (
          <span className="shrink-0 rounded-full bg-panel px-2 py-0.5 text-xs text-warn">
            重新连接中…
          </span>
        )
      }
      actions={
        <>
          {(files.length > 0 || timeline.outputs.length > 0) && (
            <IconButton
              label={timeline.outputs.length > 0 ? "文件（正在制作）" : `文件（${files.length}）`}
              active={filesOpen}
              onClick={() => setFilesOpen(true)}
              className="relative"
            >
              <Folder className="h-[18px] w-[18px]" />
              {timeline.outputs.length > 0 && (
                <span className="absolute top-1.5 right-1.5 h-2 w-2 animate-pulse rounded-full bg-accent" />
              )}
            </IconButton>
          )}
          {tabs.length > 0 && (
            <IconButton
              label={panelOpen ? "收起面板" : "展开面板"}
              active={panelOpen}
              onClick={toggle}
            >
              <PanelRight className="h-[18px] w-[18px]" />
            </IconButton>
          )}
        </>
      }
    >
      <FilesSheet
        conversationId={id}
        live={timeline.outputs}
        open={filesOpen}
        onOpenChange={setFilesOpen}
      />
      {/* 底边让出 4px：页面被缩放显示时，浏览器会把滚动区多画 1～2px，字从输入区的渐变下面漏出来。 */}
      <div
        ref={scrollerRef}
        onScroll={onScroll}
        className="page-scroll h-[calc(100%-4px)] scroll-pt-16 scroll-pb-[calc(var(--dock)+3rem)] overflow-y-auto"
      >
        <div ref={contentRef} className="flex min-h-full flex-col pb-(--dock)">
          <FloatingAvatar
            name={conv?.agentName ?? owner?.name}
            persona={owner?.persona}
            reply={latest}
            loaded={listed && loaded}
          />
          {ready ? (
            <>
              {hasMore && (
                <div className="flex justify-center pb-5 @lg:pb-8">
                  <Button
                    variant="ghost"
                    size="sm"
                    loading={loadingMore}
                    onClick={() => void loadMore(keepPosition)}
                  >
                    加载更早消息
                  </Button>
                </div>
              )}
              <MessageList blocks={blocks} conversationId={id} onAsk={ask} />
            </>
          ) : (
            <Loading className="flex-1" />
          )}
        </div>
      </div>
      <div
        ref={dockRef}
        className={cx(
          "pointer-events-none absolute inset-x-0 bottom-0 z-10 px-4 pt-1 pb-4 before:absolute before:inset-x-0 before:-top-12 before:bottom-0 before:-z-10 before:fade-dock @lg:px-8",
          // 输入框下沿离底边多远：网页会话下面没有说明文字。
          !conv || conv.kind === "web" ? "[--below:16px]" : "[--below:44px]",
        )}
      >
        {ready && <JumpToBottom away={away} onJump={jump} />}
        <div className="pointer-events-auto mx-auto max-w-[760px]">
          {conv?.kind === "scheduled" ? (
            <p className="py-3 text-center text-[13px] text-faint">
              这是定时任务的运行记录，每次运行的过程和结果都在这里
            </p>
          ) : (
            <Composer
              ref={composer}
              autoFocus
              running={running}
              attachments
              onSend={(t, attached) => {
                toBottom();
                return send(t, undefined, attached);
              }}
              onStop={() => void stop()}
              footer={target}
            />
          )}
        </div>
      </div>
    </FullBleedPane>
  );
}
