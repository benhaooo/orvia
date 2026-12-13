import { useEffect, useRef, useState } from "react";

import { linkClick, navigate } from "@/app/router";
import { useFrame } from "@/layout/AppFrame";
import { Badge, Kbd, cx } from "@/ui";
import { Clock, Compose, Search } from "@/ui/icons";

import { useConversations, useCurrentAgent } from "../api";
import { convTitle } from "../labels";
import type { ConversationSummary } from "../types";
import { ConversationRow } from "./ConversationRow";
import { Section, SidebarLabel } from "./Section";

export function ChatSidebar({
  activeId,
  path,
  footer,
}: {
  activeId: string | null;
  path: string;
  footer?: React.ReactNode;
}) {
  const { data: conversations = [] } = useConversations();
  const { agent } = useCurrentAgent();
  const frame = useFrame();
  const [query, setQuery] = useState("");
  const search = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey)) return;
      if (e.key.toLowerCase() === "k") {
        e.preventDefault();
        search.current?.focus();
      } else if (e.shiftKey && e.key.toLowerCase() === "o") {
        e.preventDefault();
        navigate("/");
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const mine = conversations.filter((c) => !agent || c.agentId === agent.id);
  const q = query.trim().toLowerCase();
  const hits = q ? mine.filter((c) => convTitle(c).toLowerCase().includes(q)) : null;
  const groups = mine.filter((c) => c.kind === "feishu_group");
  const p2p = mine.filter((c) => c.kind === "feishu_p2p");
  const tasks = mine.filter((c) => c.kind === "scheduled");
  const recent = mine.filter((c) => c.kind === "web");
  const row = (c: ConversationSummary, opts: { tag?: boolean; indent?: boolean } = {}) => (
    <ConversationRow key={c.id} c={c} active={c.id === activeId} {...opts} />
  );

  return (
    <>
      <div className="flex h-[58px] shrink-0 items-center gap-2 px-4">
        <span className="truncate text-[17px] font-semibold tracking-tight">
          {agent?.name ?? "Orvia"}
        </span>
        <Badge>{mine.length}</Badge>
      </div>

      <div className="space-y-2 px-3">
        <a
          href="/"
          onClick={(e) => {
            linkClick("/")(e);
            frame.closeDrawer();
          }}
          className="flex h-10 items-center gap-2.5 rounded-xl border border-line bg-panel px-3 text-[14px] font-medium shadow-soft transition hover:border-line-strong"
        >
          <Compose className="h-4 w-4 text-muted" />
          <span className="flex-1">新对话</span>
          <Kbd>⌘⇧O</Kbd>
        </a>
        <label className="flex h-10 items-center gap-2.5 rounded-xl bg-hover/70 px-3 text-[14px] transition focus-within:bg-hover">
          <Search className="h-4 w-4 shrink-0 text-faint" />
          <input
            ref={search}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => e.key === "Escape" && setQuery("")}
            placeholder="搜索对话"
            className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-faint"
          />
          {!query && <Kbd>⌘K</Kbd>}
        </label>
      </div>

      <nav className="mt-3 min-h-0 flex-1 overflow-y-auto px-2 pb-4">
        {hits ? (
          <>
            <SidebarLabel>搜索结果</SidebarLabel>
            {hits.length ? (
              hits.map((c) => row(c, { tag: true }))
            ) : (
              <p className="px-3 py-4 text-[13px] text-faint">没有标题包含「{query}」的对话</p>
            )}
          </>
        ) : (
          <>
            <a
              href="/tasks"
              onClick={(e) => {
                linkClick("/tasks")(e);
                frame.closeDrawer();
              }}
              className={cx(
                "relative flex items-center gap-2 rounded-lg px-2 py-[7px] text-[14px]",
                path === "/tasks" ? "bg-hover text-fg" : "text-fg/85 hover:bg-hover/70",
              )}
            >
              {path === "/tasks" && (
                <span className="absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-full bg-accent" />
              )}
              <Clock className="ml-[22px] h-4 w-4 text-muted" />
              我的定时任务
            </a>
            <div className="mt-1 space-y-1">
              {groups.length > 0 && (
                <Section id="groups" title="飞书群聊" count={groups.length}>
                  {groups.map((c) => row(c, { indent: true }))}
                </Section>
              )}
              {p2p.length > 0 && (
                <Section id="p2p" title="飞书私聊" count={p2p.length}>
                  {p2p.map((c) => row(c, { indent: true }))}
                </Section>
              )}
              {tasks.length > 0 && (
                <Section id="tasks" title="定时任务记录" count={tasks.length}>
                  {tasks.map((c) => row(c, { indent: true }))}
                </Section>
              )}
            </div>
            <SidebarLabel>最近</SidebarLabel>
            {recent.length ? (
              recent.map((c) => row(c))
            ) : (
              <p className="px-3 py-2 text-[13px] text-faint">还没有网页对话</p>
            )}
          </>
        )}
      </nav>
      {footer}
    </>
  );
}
