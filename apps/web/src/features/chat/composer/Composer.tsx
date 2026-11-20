import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { Tooltip, cx } from "@/ui";
import { ArrowUp, Spinner, Stop } from "@/ui/icons";

const MAX_HEIGHT = 240;

/** The message box: grows with the text, Enter sends (Shift+Enter for a new line), a stop button while a reply runs. */
export function Composer({
  running = false,
  disabled,
  placeholder = "有什么可以帮你？",
  footer,
  autoFocus,
  onSend,
  onStop,
}: {
  running?: boolean;
  disabled?: boolean;
  placeholder?: string;
  /** Small text under the box, e.g. which agent answers and where the message goes. */
  footer?: ReactNode;
  autoFocus?: boolean;
  onSend: (text: string) => Promise<void>;
  onStop?: () => void;
}) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const ref = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    if (autoFocus) ref.current?.focus();
  }, [autoFocus]);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, MAX_HEIGHT)}px`;
    el.style.overflowY = el.scrollHeight > MAX_HEIGHT ? "auto" : "hidden";
  }, [text]);

  async function submit() {
    const t = text.trim();
    if (!t || busy || disabled) return;
    setBusy(true);
    setError(null);
    try {
      await onSend(t);
      setText("");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  function onKey(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      void submit();
    }
  }

  const canSend = !!text.trim() && !busy && !disabled;
  return (
    <div>
      <div className="flex items-end gap-2 rounded-[24px] border border-line bg-panel py-2 pr-2 pl-5 shadow-float transition focus-within:border-line-strong">
        <textarea
          ref={ref}
          rows={1}
          value={text}
          disabled={disabled}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={onKey}
          placeholder={running ? "可以继续输入，处理完上一条后接着处理" : placeholder}
          className="max-h-[240px] min-h-[40px] flex-1 resize-none bg-transparent py-2 text-[15.5px] leading-relaxed outline-none placeholder:text-faint"
        />
        {running && onStop && (
          <Tooltip content="停止" side="top">
            <button
              onClick={onStop}
              aria-label="停止"
              className="grid h-10 w-10 shrink-0 place-items-center rounded-full border border-line text-muted transition hover:text-bad"
            >
              <Stop className="h-3.5 w-3.5" />
            </button>
          </Tooltip>
        )}
        <Tooltip content="发送（Enter）" side="top">
          <button
            onClick={() => void submit()}
            disabled={!canSend}
            aria-label="发送"
            className={cx(
              "grid h-10 w-10 shrink-0 place-items-center rounded-full transition",
              canSend ? "bg-fg text-panel hover:bg-fg/85" : "bg-sunken text-faint",
            )}
          >
            {busy ? <Spinner className="h-4 w-4" /> : <ArrowUp className="h-[18px] w-[18px]" />}
          </button>
        </Tooltip>
      </div>
      {(error || footer) && (
        <div className="mt-2 flex items-center gap-3 px-3 text-[12.5px]">
          {error && <span className="text-bad">{error}</span>}
          {footer && <span className="ml-auto text-faint">{footer}</span>}
        </div>
      )}
    </div>
  );
}
