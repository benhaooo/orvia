import { useCallback, useEffect, useRef, useState } from "react";

import { panelVisible, usePanel } from "@/features/panel";
import { PaneHeader } from "@/layout/PaneHeader";
import { Badge, Button, IconButton, Loading } from "@/ui";
import { Folder, PanelRight } from "@/ui/icons";

import { useAgentSummaries, useConversationFiles, useConversations } from "../api";
import { Composer, type ComposerHandle } from "../composer/Composer";
import { convTitle, KIND_LABEL } from "../labels";
import { useChat } from "../store";
import { myOpenRuns } from "../timeline";
import { FilesSheet } from "./Files";
import { useFollowBottom } from "./followBottom";
import { JumpToBottom } from "./JumpToBottom";
import { MessageList } from "./MessageList";

/** 一个会话一个实例：换会话时由调用方用 key 重新挂载。 */
export function ConversationView({ id }: { id: string }) {
  const { timeline, ready, connected, send, stop, me, hasMore, loadingMore, loadMore } = useChat();
  const { data: conversations = [] } = useConversations();
  const conv = conversations.find((c) => c.id === id);
  const { data: agents } = useAgentSummaries();
  const persona = agents?.find((a) => a.id === conv?.agentId)?.persona;
  const running = myOpenRuns(timeline, me?.id).length > 0;
  const { tabs, toggle, clear } = usePanel();
  const panelOpen = usePanel(panelVisible);
  const { data: files = [] } = useConversationFiles(id);
  const [filesOpen, setFilesOpen] = useState(false);

  useEffect(() => clear, [clear]);

  const composer = useRef<ComposerHandle>(null);
  const ask = useCallback((text: string) => composer.current?.fill(text), []);

  const { scrollerRef, contentRef, onScroll, toBottom, jump, keepPosition, away } =
    useFollowBottom();

  const target =
    conv?.kind === "feishu_group"
      ? `会发到飞书群「${conv.title ?? ""}」，群里所有人都能看到`
      : conv?.kind === "feishu_p2p"
        ? "会同步发到你和机器人的飞书单聊"
        : null;

  return (
    <>
      <PaneHeader
        title={conv ? convTitle(conv) : "新对话"}
        meta={
          <>
            {conv && conv.kind !== "web" && <Badge>{KIND_LABEL[conv.kind]}</Badge>}
            {!connected && <span className="text-xs text-warn">重新连接中…</span>}
          </>
        }
        actions={
          <>
            {(files.length > 0 || timeline.liveOutputs.length > 0) && (
              <IconButton
                label={
                  timeline.liveOutputs.length > 0 ? "文件（正在制作）" : `文件（${files.length}）`
                }
                active={filesOpen}
                onClick={() => setFilesOpen(true)}
                className="relative"
              >
                <Folder className="h-[18px] w-[18px]" />
                {timeline.liveOutputs.length > 0 && (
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
      />
      <FilesSheet
        conversationId={id}
        live={timeline.liveOutputs}
        open={filesOpen}
        onOpenChange={setFilesOpen}
      />
      <div className="relative flex min-h-0 flex-1 flex-col">
        <div
          ref={scrollerRef}
          onScroll={onScroll}
          className="page-scroll min-h-0 flex-1 overflow-y-auto"
        >
          {ready ? (
            <div ref={contentRef}>
              {hasMore && (
                <div className="flex justify-center pt-3">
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
              <MessageList
                conversationId={id}
                agentName={conv?.agentName}
                persona={persona}
                onAsk={ask}
              />
            </div>
          ) : (
            <Loading className="h-full" />
          )}
        </div>
        {ready && <JumpToBottom away={away} onJump={jump} />}
      </div>
      <div className="shrink-0 px-4 pt-1 pb-4 md:px-8">
        <div className="mx-auto max-w-[760px]">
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
              footer={[conv?.agentName, target].filter(Boolean).join(" · ")}
            />
          )}
        </div>
      </div>
    </>
  );
}
