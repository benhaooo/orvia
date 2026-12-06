import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { sourceOf, useSources, type Source } from "@/features/sources";
import { PaneHeader } from "@/layout/PaneHeader";
import { Badge, IconButton, Loading } from "@/ui";
import { Folder, PanelRight } from "@/ui/icons";
import { Composer } from "../composer/Composer";
import { convTitle, KIND_LABEL } from "../labels";
import { useAgentSummaries, useConversations } from "../api";
import { useChat } from "../store";
import { myOpenRuns } from "../timeline";
import { FilesSheet, useConversationFiles } from "./Files";
import { MessageList } from "./MessageList";

export function ConversationView({ id }: { id: string }) {
  const { timeline, ready, connected, send, stop, me } = useChat();
  const { data: conversations = [] } = useConversations();
  const conv = conversations.find((c) => c.id === id);
  const { data: agents } = useAgentSummaries();
  const persona = agents?.find((a) => a.id === conv?.agentId)?.persona;
  const running = myOpenRuns(timeline, me?.id).length > 0;
  const { tabs, show, closeAll } = useSources();
  const { data: files = [] } = useConversationFiles(id);
  const [filesOpen, setFilesOpen] = useState(false);

  // Everything the agent looked at in this conversation; the header button opens the latest.
  const sources = useMemo(
    () => timeline.items.flatMap((it) => (it.kind === "tool" ? [sourceOf(it, id)] : [])).filter((s): s is Source => !!s),
    [timeline.items, id],
  );
  useEffect(() => closeAll, [id, closeAll]);

  const scroller = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  useLayoutEffect(() => {
    const el = scroller.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [timeline.items, ready]);
  useEffect(() => {
    stick.current = true;
  }, [id]);

  const target =
    conv?.kind === "feishu_group" ? `会发到飞书群「${conv.title ?? ""}」，群里所有人都能看到` : conv?.kind === "feishu_p2p" ? "会同步发到你和机器人的飞书单聊" : null;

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
                label={timeline.liveOutputs.length > 0 ? "文件（正在制作）" : `文件（${files.length}）`}
                active={filesOpen}
                onClick={() => setFilesOpen(true)}
                className="relative"
              >
                <Folder className="h-[18px] w-[18px]" />
                {timeline.liveOutputs.length > 0 && <span className="absolute top-1.5 right-1.5 h-2 w-2 animate-pulse rounded-full bg-accent" />}
              </IconButton>
            )}
            {sources.length > 0 && (
              <IconButton label={tabs.length ? "关闭资料面板" : "打开资料面板"} active={tabs.length > 0} onClick={() => (tabs.length ? closeAll() : show(sources.at(-1)!))}>
                <PanelRight className="h-[18px] w-[18px]" />
              </IconButton>
            )}
          </>
        }
      />
      <FilesSheet conversationId={id} live={timeline.liveOutputs} open={filesOpen} onOpenChange={setFilesOpen} />
      <div
        ref={scroller}
        onScroll={(e) => {
          const el = e.currentTarget;
          stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
        }}
        className="min-h-0 flex-1 page-scroll overflow-y-auto"
      >
        {ready ? <MessageList conversationId={id} persona={persona} /> : <Loading className="h-full" />}
      </div>
      <div className="shrink-0 px-4 pt-1 pb-4 md:px-8">
        <div className="mx-auto max-w-[760px]">
          {conv?.kind === "scheduled" ? (
            <p className="py-3 text-center text-[13px] text-faint">这是定时任务的运行记录，每次运行的过程和结果都在这里</p>
          ) : (
            <Composer
              key={id}
              autoFocus
              running={running}
              attachments
              onSend={(t, files) => send(t, undefined, files)}
              onStop={() => void stop()}
              footer={[conv?.agentName, target].filter(Boolean).join(" · ")}
            />
          )}
        </div>
      </div>
    </>
  );
}
