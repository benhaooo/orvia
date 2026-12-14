import { useState, type ReactNode } from "react";

import { fmtDuration } from "@/lib/format";
import { cx } from "@/ui";
import {
  Check,
  Chevron,
  Clock,
  Doc,
  Message,
  Monitor,
  Paperclip,
  Pencil,
  Search,
  Spinner,
  Users,
  X,
} from "@/ui/icons";

import type { ToolItem } from "../blocks";

export function Activity({
  tools,
  live,
  writing,
  startedAt,
  endedAt,
}: {
  tools: ToolItem[];
  live: boolean;
  writing?: boolean;
  startedAt?: string;
  endedAt?: string;
}) {
  const [open, setOpen] = useState(false);
  const current = tools.findLast((t) => !t.done);
  const failed = tools.filter((t) => t.done && t.ok === false).length;
  const took = startedAt && endedAt ? Date.parse(endedAt) - Date.parse(startedAt) : null;

  const steps = `${tools.length} 个步骤${failed ? `，${failed} 个失败` : ""}`;
  const summary = live
    ? `${current ? `正在${current.label}…` : writing ? "正在回复…" : "思考中…"}${tools.length ? ` · ${steps}` : ""}`
    : `${took !== null ? `处理用时 ${fmtDuration(took)}` : "处理完成"} · ${steps}`;

  return (
    <div className="border-b border-line pb-3">
      <button
        onClick={() => tools.length && setOpen(!open)}
        className="group flex items-center gap-1.5 text-[14px] text-faint hover:text-muted"
      >
        {live && <Spinner className="h-3.5 w-3.5" />}
        <span>{summary}</span>
        {tools.length > 0 && (
          <Chevron className={cx("h-3.5 w-3.5 transition", open && "rotate-90")} />
        )}
      </button>
      {open && (
        <ol className="mt-2.5 space-y-0.5">
          {tools.map((t) => (
            <ToolRow key={t.key} t={t} />
          ))}
        </ol>
      )}
    </div>
  );
}

function ToolRow({ t }: { t: ToolItem }) {
  const [open, setOpen] = useState(false);
  const failed = t.done && t.ok === false;
  const body = t.output?.trim();
  return (
    <li>
      <button
        onClick={() => body && setOpen(!open)}
        className="flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left hover:bg-sunken"
      >
        <span
          className={cx(
            "grid h-6 w-6 shrink-0 place-items-center rounded-md",
            failed ? "bg-bad/10 text-bad" : "bg-sunken text-muted",
          )}
        >
          {ICON[t.name] ?? (t.toolKind && BY_KIND[t.toolKind]) ?? (
            <Search className="h-3.5 w-3.5" />
          )}
        </span>
        <span className="shrink-0 text-[13.5px]">{t.label}</span>
        <span className="min-w-0 flex-1 truncate text-[13px] text-faint">{detail(t)}</span>
        {t.ms != null && (
          <span className="shrink-0 text-[12px] text-faint tabular-nums">{fmtDuration(t.ms)}</span>
        )}
        {!t.done ? (
          <Spinner className="h-3.5 w-3.5 shrink-0 text-faint" />
        ) : failed ? (
          <X className="h-3.5 w-3.5 shrink-0 text-bad" />
        ) : (
          <Check className="h-3.5 w-3.5 shrink-0 text-ok" />
        )}
      </button>
      {open && body && (
        <pre className="mx-2 mt-1 mb-2 max-h-72 overflow-auto rounded-lg border border-line bg-sunken/60 px-3 py-2.5 font-mono text-[12px] leading-relaxed break-all whitespace-pre-wrap text-muted">
          {body}
        </pre>
      )}
    </li>
  );
}

const ICON: Record<string, ReactNode> = {
  search_docs: <Search className="h-3.5 w-3.5" />,
  read_doc: <Doc className="h-3.5 w-3.5" />,
  read_chat: <Message className="h-3.5 w-3.5" />,
  list_my_chats: <Users className="h-3.5 w-3.5" />,
  send_message: <Message className="h-3.5 w-3.5" />,
  current_time: <Clock className="h-3.5 w-3.5" />,
  create_scheduled_task: <Clock className="h-3.5 w-3.5" />,
  list_scheduled_tasks: <Clock className="h-3.5 w-3.5" />,
  manage_scheduled_task: <Clock className="h-3.5 w-3.5" />,
  bash: <Monitor className="h-3.5 w-3.5" />,
  view: <Doc className="h-3.5 w-3.5" />,
  create_file: <Doc className="h-3.5 w-3.5" />,
  str_replace: <Doc className="h-3.5 w-3.5" />,
  present_files: <Paperclip className="h-3.5 w-3.5" />,
};

/** 连接器工具图标映射，按工具描述声明的 kind 取值。 */
const BY_KIND: Record<string, ReactNode> = {
  search: <Search className="h-3.5 w-3.5" />,
  read: <Doc className="h-3.5 w-3.5" />,
  send: <Message className="h-3.5 w-3.5" />,
  write: <Pencil className="h-3.5 w-3.5" />,
};

function textArg(value: unknown): string {
  return typeof value === "string" || typeof value === "number" ? String(value) : "";
}

function detail(t: ToolItem): string {
  const a = t.args ?? {};
  switch (t.name) {
    case "search_docs":
      return [
        a.query && `「${textArg(a.query)}」`,
        a.mine && "我创建的",
        a.sort === "recently_edited" && "最近编辑",
        a.sort === "recently_opened" && "最近打开",
      ]
        .filter(Boolean)
        .join(" · ");
    case "read_doc":
      return textArg(a.url);
    case "read_chat":
      return [
        a.chat === "current" ? "当前会话" : a.chat && `「${textArg(a.chat)}」`,
        textArg(a.date),
        a.hours && `${textArg(a.hours)} 小时`,
      ]
        .filter(Boolean)
        .join(" · ");
    case "send_message":
      return `${a.to === "group" ? "群" : ""}「${textArg(a.name)}」`;
    case "create_scheduled_task":
      return textArg(a.name);
    case "bash":
      return textArg(a.command).split("\n")[0];
    case "view":
    case "create_file":
    case "str_replace":
      return textArg(a.path).replace(/^\/workspace\//, "");
    case "present_files":
      return Array.isArray(a.paths)
        ? a.paths
            .filter((p): p is string => typeof p === "string")
            .map((p) => p.split("/").pop())
            .join("、")
        : "";
    default:
      return t.summary ?? "";
  }
}
