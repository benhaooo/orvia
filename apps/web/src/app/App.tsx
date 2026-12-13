import { useEffect } from "react";

import { useLinkFirst } from "@/features/account";
import { AdminApp } from "@/features/admin";
import { Login, nextPath, useMe, type Me } from "@/features/auth";
import { ChatApp, useChat } from "@/features/chat";
import { Logo, Spinner } from "@/ui/icons";

import { AppRail, MobileNav } from "./AppNav";
import { navigate, usePath } from "./router";

export function App() {
  const path = usePath();
  const { data: me, isPending, isError } = useMe();
  const init = useChat((s) => s.init);

  useEffect(() => {
    if (me) init(me);
  }, [me, init]);

  if (isPending) {
    return (
      <div className="grid h-full place-items-center">
        <div className="flex items-center gap-3 text-sm text-muted">
          <Logo className="h-7 w-7" />
          <Spinner className="h-4 w-4" />
        </div>
      </div>
    );
  }
  if (!me || isError) return <Login />;
  return <SignedIn me={me} path={path} />;
}

function SignedIn({ me, path }: { me: Me; path: string }) {
  useLinkFirst(me.id, path);
  if (path === "/login") {
    // next 可能是服务端路由（如连接器的授权链接），必须通过整页跳转才能触发。
    const to = nextPath();
    if (to.startsWith("/api/")) location.replace(to);
    else navigate(to, { replace: true });
    return null;
  }

  if (path.startsWith("/admin")) {
    if (me.role !== "admin") {
      navigate("/", { replace: true });
      return null;
    }
    return (
      <AdminApp
        path={path}
        me={me}
        rail={<AppRail me={me} area="admin" />}
        mobileNav={<MobileNav me={me} area="admin" />}
      />
    );
  }
  return (
    <ChatApp
      me={me}
      path={path}
      rail={<AppRail me={me} area="chat" />}
      mobileNav={<MobileNav me={me} area="chat" />}
    />
  );
}
