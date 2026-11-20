import { useState } from "react";
import { Badge, cx, IconButton, Loading, Tooltip } from "@/ui";
import { Check, Copy, External, X } from "@/ui/icons";
import { useSourceText } from "./api";
import { useSources } from "./store";
import type { Source } from "./types";
import { ChatView } from "./views/ChatView";
import { DocView } from "./views/DocView";
import { SearchView } from "./views/SearchView";

const KIND: Record<Source["kind"], string> = { doc: "飞书文档", chat: "聊天记录", search: "搜索结果" };

/** The side pane: tabs of opened sources and the selected one's full content. */
export function SourcePanel() {
  const { tabs, active, select, close, closeAll } = useSources();
  const current = tabs.find((t) => t.key === active);
  const text = useSourceText(current);
  const [copied, setCopied] = useState(false);

  if (!current) return null;

  function copy() {
    void navigator.clipboard.writeText(text ?? current!.excerpt).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  }

  return (
    <>
      <header className="flex h-[58px] shrink-0 items-center gap-2 border-b border-line px-3">
        <div className="flex min-w-0 flex-1 gap-1 overflow-x-auto">
          {tabs.map((t) => (
            <div
              key={t.key}
              className={cx(
                "group flex max-w-[220px] shrink-0 items-center gap-1 rounded-lg py-1 pr-1 pl-2.5 text-[13px]",
                t.key === active ? "bg-hover text-fg" : "text-muted hover:bg-hover/60",
              )}
            >
              <button onClick={() => select(t.key)} className="min-w-0 truncate font-mono text-[12.5px]">
                {t.title}
              </button>
              <button onClick={() => close(t.key)} className="rounded p-0.5 text-faint hover:bg-line hover:text-fg" aria-label="关闭">
                <X className="h-3 w-3" />
              </button>
            </div>
          ))}
        </div>
        {current.url && (
          <Tooltip content="在飞书中打开">
            <a
              href={current.url}
              target="_blank"
              rel="noreferrer"
              aria-label="在飞书中打开"
              className="grid h-8 w-8 place-items-center rounded-lg text-muted hover:bg-hover hover:text-fg"
            >
              <External className="h-4 w-4" />
            </a>
          </Tooltip>
        )}
        <IconButton label={copied ? "已复制" : "复制全文"} onClick={copy}>
          {copied ? <Check className="h-4 w-4 text-ok" /> : <Copy className="h-4 w-4" />}
        </IconButton>
        <IconButton label="关闭面板" onClick={closeAll}>
          <X className="h-4 w-4" />
        </IconButton>
      </header>
      <div className="flex shrink-0 items-center gap-2 border-b border-line px-5 py-2.5 font-mono text-[12px] text-faint">
        <Badge>{KIND[current.kind]}</Badge>
        <span className="truncate">{current.meta}</span>
        {text !== undefined && <span className="ml-auto shrink-0">{text.length.toLocaleString("zh-CN")} 字</span>}
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {text === undefined ? (
          <Loading />
        ) : current.kind === "doc" ? (
          <DocView text={text} />
        ) : current.kind === "chat" ? (
          <ChatView text={text} />
        ) : (
          <SearchView text={text} />
        )}
      </div>
    </>
  );
}
