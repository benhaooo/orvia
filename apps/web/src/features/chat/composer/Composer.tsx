import {
  useImperativeHandle,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
  type Ref,
} from "react";
import { flushSync } from "react-dom";

import { Tooltip, cx } from "@/ui";
import { ArrowUp, Paperclip, Spinner, Stop, X } from "@/ui/icons";

const MAX_HEIGHT = 240;
const MAX_FILES = 10;
const MAX_SIZE = 50 << 20;

/** 待发送的附件。id 只用于列表渲染：同名文件可以重复添加。 */
type Attached = { id: number; file: File };
let nextId = 0;

/** 让输入框高度跟着内容走，超过 MAX_HEIGHT 后改为内部滚动。 */
function fit(el: HTMLTextAreaElement) {
  el.style.height = "auto";
  el.style.height = `${Math.min(el.scrollHeight, MAX_HEIGHT)}px`;
  el.style.overflowY = el.scrollHeight > MAX_HEIGHT ? "auto" : "hidden";
}

export interface ComposerHandle {
  /** 把一句话接在已有内容后面。上一次放进来的话没被改过时换成新的，反复点按钮不会越积越多。 */
  fill: (text: string) => void;
}

export function Composer({
  ref: handle,
  running = false,
  disabled,
  placeholder = "有什么可以帮你？",
  footer,
  autoFocus,
  onSend,
  onStop,
  attachments = false,
}: {
  ref?: Ref<ComposerHandle>;
  running?: boolean;
  disabled?: boolean;
  placeholder?: string;
  footer?: ReactNode;
  autoFocus?: boolean;
  onSend: (text: string, files: File[]) => Promise<void>;
  onStop?: () => void;
  attachments?: boolean;
}) {
  const [text, setText] = useState("");
  const [files, setFiles] = useState<Attached[]>([]);
  const [dragging, setDragging] = useState(false);
  const picker = useRef<HTMLInputElement>(null);

  function add(list: FileList | File[] | null) {
    if (!attachments || !list) return;
    const picked = Array.from(list);
    const big = picked.find((f) => f.size > MAX_SIZE);
    if (big) setError(`「${big.name}」超过 50 MB`);
    const fresh = picked.filter((f) => f.size <= MAX_SIZE).map((file) => ({ id: nextId++, file }));
    setFiles((cur) => [...cur, ...fresh].slice(0, MAX_FILES));
  }
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const ref = useRef<HTMLTextAreaElement>(null);
  const filled = useRef("");

  useImperativeHandle(handle, () => ({
    fill(added) {
      const el = ref.current;
      if (!el) return;
      const last = filled.current;
      const own = (last && text.endsWith(last) ? text.slice(0, -last.length) : text).trimEnd();
      const next = own ? `${own}\n${added}` : added;
      filled.current = added;
      // 高度要按新内容算，先让它显示出来。
      flushSync(() => setText(next));
      fit(el);
      el.focus();
      el.setSelectionRange(next.length, next.length);
    },
  }));

  async function submit() {
    const t = text.trim();
    if ((!t && files.length === 0) || busy || disabled) return;
    setBusy(true);
    setError(null);
    try {
      await onSend(
        t,
        files.map((a) => a.file),
      );
      setText("");
      setFiles([]);
      if (ref.current) ref.current.style.height = "";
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

  const canSend = (!!text.trim() || files.length > 0) && !busy && !disabled;
  return (
    <div
      onDragOver={(e) => {
        if (!attachments || !e.dataTransfer.types.includes("Files")) return;
        e.preventDefault();
        setDragging(true);
      }}
      onDragLeave={() => setDragging(false)}
      onDrop={(e) => {
        if (!attachments) return;
        e.preventDefault();
        setDragging(false);
        add(e.dataTransfer.files);
      }}
    >
      {files.length > 0 && (
        <div className="mb-2 flex flex-wrap gap-2 px-1">
          {files.map(({ id, file: f }) => (
            <span
              key={id}
              className="flex max-w-[240px] items-center gap-1.5 rounded-lg border border-line bg-panel py-1 pr-1 pl-2.5 text-[13px]"
            >
              <Paperclip className="h-3.5 w-3.5 shrink-0 text-faint" />
              <span className="truncate">{f.name}</span>
              <button
                type="button"
                aria-label={`移除 ${f.name}`}
                disabled={busy}
                onClick={() => setFiles((cur) => cur.filter((a) => a.id !== id))}
                className="rounded p-0.5 text-faint hover:bg-hover hover:text-fg"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </span>
          ))}
        </div>
      )}
      <div
        className={cx(
          "flex items-end gap-2 rounded-[24px] border bg-panel/70 py-2 pr-2 shadow-float backdrop-blur-sm transition focus-within:border-line-strong",
          attachments ? "pl-2" : "pl-5",
          dragging ? "border-accent" : "border-line",
        )}
      >
        {attachments && (
          <>
            <input
              ref={picker}
              type="file"
              multiple
              hidden
              onChange={(e) => {
                add(e.target.files);
                e.target.value = "";
              }}
            />
            <Tooltip content="添加文件" side="top">
              <button
                type="button"
                onClick={() => picker.current?.click()}
                disabled={disabled || busy}
                aria-label="添加文件"
                className="grid h-10 w-10 shrink-0 place-items-center rounded-full text-muted transition hover:bg-hover hover:text-fg"
              >
                <Paperclip className="h-[18px] w-[18px]" />
              </button>
            </Tooltip>
          </>
        )}
        <textarea
          onPaste={(e) => {
            if (attachments && e.clipboardData.files.length > 0) {
              e.preventDefault();
              add(e.clipboardData.files);
            }
          }}
          ref={ref}
          rows={1}
          value={text}
          disabled={disabled}
          autoFocus={autoFocus}
          onChange={(e) => {
            setText(e.target.value);
            fit(e.target);
          }}
          onKeyDown={onKey}
          // 字号小于 16px 时，iPhone 上点进输入框会把整页放大，所以触屏上用 16px。
          placeholder={running ? "继续补充，会一起处理" : placeholder}
          className="max-h-[240px] min-h-[40px] flex-1 resize-none bg-transparent py-2 text-[15.5px] leading-relaxed outline-none placeholder:text-faint pointer-coarse:text-[16px]"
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
