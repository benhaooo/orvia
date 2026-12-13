import { Toast as T } from "radix-ui";
import { useEffect, useState } from "react";

import { cx } from "./cx";
import { Check, X } from "./icons";

type Tone = "ok" | "error" | "info";
interface Item {
  id: number;
  text: string;
  tone: Tone;
}

let push: ((t: Item) => void) | null = null;
let seq = 0;

/** 屏幕底部自动消失的轻提示。需预先挂载 <ToastHost />。 */
export function toast(text: string, tone: Tone = "ok") {
  push?.({ id: ++seq, text, tone });
}

export function ToastHost() {
  const [items, setItems] = useState<Item[]>([]);
  useEffect(() => {
    push = (t) => setItems((xs) => [...xs.slice(-2), t]);
    return () => {
      push = null;
    };
  }, []);

  return (
    <T.Provider swipeDirection="down" duration={3500}>
      {items.map((t) => (
        <T.Root
          key={t.id}
          onOpenChange={(open) => !open && setItems((xs) => xs.filter((x) => x.id !== t.id))}
          className="toast flex items-center gap-2.5 rounded-xl border border-line bg-panel py-2.5 pr-3 pl-3 text-[13.5px] shadow-float"
        >
          <span
            className={cx(
              "grid h-5 w-5 shrink-0 place-items-center rounded-full",
              t.tone === "error"
                ? "bg-bad/10 text-bad"
                : t.tone === "ok"
                  ? "bg-ok/10 text-ok"
                  : "bg-sunken text-muted",
            )}
          >
            {t.tone === "error" ? <X className="h-3 w-3" /> : <Check className="h-3 w-3" />}
          </span>
          <T.Description className="min-w-0 flex-1">{t.text}</T.Description>
        </T.Root>
      ))}
      <T.Viewport className="fixed bottom-5 left-1/2 z-[60] flex w-[min(420px,calc(100vw-32px))] -translate-x-1/2 flex-col gap-2 outline-none" />
    </T.Provider>
  );
}
