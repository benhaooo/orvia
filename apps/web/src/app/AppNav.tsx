import { useState } from "react";
import { logout, type Me } from "@/features/auth";
import { useChat, useConversations, useCurrentAgent } from "@/features/chat";
import { GrantsDialog } from "@/features/grants";
import { AccountButton, Rail, RailItem } from "@/layout/Rail";
import { PixelAvatar } from "@/features/persona";
import { Avatar, IconButton, cx } from "@/ui";
import { Gear, Key, Logout } from "@/ui/icons";
import { linkClick } from "./router";

type Area = "chat" | "admin";

/** Desktop: the rail. Agents (with how many of their conversations are busy), the admin console, the account. */
export function AppRail({ me, area }: { me: Me; area: Area }) {
  const { agents, agentId } = useCurrentAgent();
  const { data: conversations = [] } = useConversations();
  const pickAgent = useChat((s) => s.pickAgent);
  const [grants, setGrants] = useState(false);
  return (
    <Rail
      bottom={
        <>
          {me.role === "admin" && (
            <RailItem to="/admin" label="管理" active={area === "admin"}>
              <span className="grid h-10 w-10 place-items-center rounded-full border border-line bg-panel text-muted">
                <Gear className="h-[18px] w-[18px]" />
              </span>
            </RailItem>
          )}
          <AccountButton name={me.name} avatarUrl={me.avatarUrl} role={me.role === "admin" ? "管理员" : "成员"} onGrants={() => setTimeout(() => setGrants(true))} onLogout={() => void logout()} />
          <GrantsDialog open={grants} onOpenChange={setGrants} />
        </>
      }
    >
      {agents.map((a) => {
        const busy = conversations.filter((c) => c.agentId === a.id && c.running).length;
        return (
          <RailItem key={a.id} to="/" label={a.name} active={area === "chat" && a.id === agentId} badge={busy} square onSelect={() => pickAgent(a.id)}>
            <PixelAvatar persona={a.persona} size={48} state={busy ? "think" : "idle"} animate={busy > 0} />
          </RailItem>
        );
      })}
    </Rail>
  );
}

/** Phones (no rail): the same destinations at the bottom of the sidebar drawer. */
export function MobileNav({ me, area }: { me: Me; area: Area }) {
  const { agents, agentId } = useCurrentAgent();
  const pickAgent = useChat((s) => s.pickAgent);
  const [grants, setGrants] = useState(false);
  return (
    <div className="border-t border-line p-3 md:hidden">
      {agents.length > 1 && (
        <div className="mb-2 flex flex-wrap gap-1.5">
          {agents.map((a) => (
            <button
              key={a.id}
              onClick={() => pickAgent(a.id)}
              className={cx("flex items-center gap-1 rounded-full py-0.5 pr-2.5 pl-0.5 text-[13px]", a.id === agentId ? "bg-hover font-medium" : "text-muted")}
            >
              <PixelAvatar persona={a.persona} size={32} />
              {a.name}
            </button>
          ))}
        </div>
      )}
      <div className="flex items-center gap-2.5">
        <Avatar name={me.name} src={me.avatarUrl} />
        <span className="min-w-0 flex-1 truncate text-[14px] font-medium">{me.name}</span>
        {me.role === "admin" && (
          <a href={area === "chat" ? "/admin" : "/"} onClick={linkClick(area === "chat" ? "/admin" : "/")} className="rounded-lg px-2.5 py-1.5 text-[13px] text-muted hover:bg-hover">
            {area === "chat" ? "管理后台" : "回到对话"}
          </a>
        )}
        <IconButton label="我的授权" onClick={() => setGrants(true)}>
          <Key className="h-4 w-4" />
        </IconButton>
        <IconButton label="退出登录" onClick={() => void logout()}>
          <Logout className="h-4 w-4" />
        </IconButton>
        <GrantsDialog open={grants} onOpenChange={setGrants} />
      </div>
    </div>
  );
}
