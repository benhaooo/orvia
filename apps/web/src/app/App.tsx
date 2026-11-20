import { useEffect } from "react";
import { AdminApp } from "@/features/admin";
import { Login, useMe } from "@/features/auth";
import { ChatApp, useChat } from "@/features/chat";
import { Logo, Spinner } from "@/ui/icons";
import { AppRail, MobileNav } from "./AppNav";
import { navigate, usePath } from "./router";

/** Signs in, then routes: /admin… is the admin console (admins only), everything else the chat side. */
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

  if (path.startsWith("/admin")) {
    if (me.role !== "admin") {
      navigate("/", { replace: true });
      return null;
    }
    return <AdminApp path={path} me={me} rail={<AppRail me={me} area="admin" />} mobileNav={<MobileNav me={me} area="admin" />} />;
  }
  return <ChatApp me={me} path={path} rail={<AppRail me={me} area="chat" />} mobileNav={<MobileNav me={me} area="chat" />} />;
}
