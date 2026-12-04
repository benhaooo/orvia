import { useEffect, useState, type ReactNode } from "react";
import { AlertDialog as A } from "radix-ui";
import { Button } from "./Button";

interface Request {
  title: ReactNode;
  body?: ReactNode;
  confirmLabel?: string;
  /** Destructive: the confirm button is red. */
  danger?: boolean;
  resolve: (ok: boolean) => void;
}

let show: ((r: Request) => void) | null = null;

/** Asks the user to confirm, in our own dialog. Resolves true on confirm. Needs <ConfirmHost /> mounted. */
export function confirmDialog(opts: Omit<Request, "resolve">): Promise<boolean> {
  return new Promise((resolve) => (show ? show({ ...opts, resolve }) : resolve(window.confirm(String(opts.title)))));
}

/** Renders confirmDialog() requests; mount once near the root. */
export function ConfirmHost() {
  const [req, setReq] = useState<Request | null>(null);
  useEffect(() => {
    show = setReq;
    return () => {
      show = null;
    };
  }, []);

  const close = (ok: boolean) => {
    req?.resolve(ok);
    setReq(null);
  };

  return (
    <A.Root open={!!req} onOpenChange={(o) => !o && close(false)}>
      <A.Portal>
        <A.Overlay className="overlay fixed inset-0 z-40 bg-black/25 backdrop-blur-[2px] dark:bg-black/60" />
        <A.Content className="pop fixed top-1/2 left-1/2 z-50 w-[min(420px,calc(100vw-32px))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-panel p-5 shadow-float outline-none">
          <A.Title className="text-[16px] font-semibold tracking-tight">{req?.title}</A.Title>
          <A.Description className={req?.body ? "mt-2 text-[14px] leading-relaxed text-muted" : "sr-only"}>{req?.body ?? req?.title}</A.Description>
          <div className="mt-5 flex justify-end gap-2">
            <A.Cancel asChild>
              <Button onClick={() => close(false)}>取消</Button>
            </A.Cancel>
            <A.Action asChild>
              <Button variant={req?.danger ? "destructive" : "primary"} onClick={() => close(true)}>
                {req?.confirmLabel ?? "确定"}
              </Button>
            </A.Action>
          </div>
        </A.Content>
      </A.Portal>
    </A.Root>
  );
}
