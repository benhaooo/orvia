import { useEffect, type ReactNode } from "react";
import { AccountPage } from "@/features/account";
import type { Me } from "@/features/auth";
import { SourcePanel, useSources } from "@/features/sources";
import { TasksPage } from "@/features/tasks";
import { AppFrame } from "@/layout/AppFrame";
import { ConversationView } from "./conversation/ConversationView";
import { Home } from "./home/Home";
import { ChatSidebar } from "./sidebar/ChatSidebar";
import { useChat } from "./store";

export function ChatApp({ me, path, rail, mobileNav }: { me: Me; path: string; rail: ReactNode; mobileNav: ReactNode }) {
  const open = useChat((s) => s.open);
  const send = useChat((s) => s.send);
  const hasSource = useSources((s) => s.tabs.length > 0);
  const routeId = path.match(/^\/c\/([0-9a-f-]{36})/)?.[1] ?? null;

  useEffect(() => {
    open(routeId);
  }, [routeId, open]);

  return (
    <AppFrame rail={rail} sidebar={<ChatSidebar activeId={routeId} path={path} footer={mobileNav} />} aside={routeId && hasSource ? <SourcePanel /> : undefined}>
      {routeId ? (
        <ConversationView id={routeId} />
      ) : path === "/tasks" ? (
        <TasksPage onTry={(t) => send(t)} />
      ) : path === "/me" ? (
        <AccountPage me={me} />
      ) : (
        <Home me={me} />
      )}
    </AppFrame>
  );
}
