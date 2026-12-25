import { useLayoutEffect, useRef, useState } from "react";

import { fmtDuration } from "@/lib/format";
import { Markdown, cx } from "@/ui";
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
  X,
} from "@/ui/icons";

import type { StepItem, ToolItem } from "../blocks";
import type { ToolKind } from "../types";

/** 进行中时展开并停在最新一步，结束后收成一行摘要，点开查看全部步骤。 */
export function Activity({
  steps,
  live,
  writing,
  startedAt,
  endedAt,
}: {
  steps: StepItem[];
  live: boolean;
  writing?: boolean;
  startedAt?: string;
  endedAt?: string;
}) {
  const [open, setOpen] = useState(false);
  const tools = steps.filter((s): s is ToolItem => s.kind === "tool");
  const current = tools.findLast((t) => !t.done);
  const failed = tools.filter((t) => t.done && t.ok === false).length;
  const took = startedAt && endedAt ? Date.parse(endedAt) - Date.parse(startedAt) : null;
  const count = `${tools.length} 个步骤${failed ? `，${failed} 个失败` : ""}`;
  const expandable = !live && steps.length > 0;

  return (
    <div>
      <button
        disabled={!expandable}
        aria-expanded={live || open}
        onClick={() => setOpen(!open)}
        className="flex items-center gap-1.5 text-[14px] text-faint enabled:hover:text-muted"
      >
        {live ? (
          <span className="shimmer">
            {current ? `正在${current.label}…` : writing ? "正在回复…" : "思考中…"}
          </span>
        ) : (
          <span>{took !== null ? `处理用时 ${fmtDuration(took)}` : "处理完成"}</span>
        )}
        {tools.length > 0 && <span>· {count}</span>}
        {expandable && <Chevron className={cx("h-3.5 w-3.5 transition", open && "rotate-90")} />}
      </button>
      {live ? steps.length > 0 && <LiveSteps steps={steps} /> : open && <Steps steps={steps} />}
    </div>
  );
}

const LIVE_HEIGHT = 176;

/** 固定高度、贴底显示最新几步；更早的步骤从顶部淡出。 */
function LiveSteps({ steps }: { steps: StepItem[] }) {
  const inner = useRef<HTMLDivElement>(null);
  const [clipped, setClipped] = useState(false);
  useLayoutEffect(() => {
    const el = inner.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setClipped(el.offsetHeight > LIVE_HEIGHT));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return (
    <div
      className={cx(
        "flex flex-col justify-end overflow-hidden",
        clipped && "[mask-image:linear-gradient(to_bottom,transparent,black_48px)]",
      )}
      style={{ maxHeight: LIVE_HEIGHT }}
    >
      <div ref={inner}>
        <Steps steps={steps} />
      </div>
    </div>
  );
}

function Steps({ steps }: { steps: StepItem[] }) {
  return (
    <ol className="mt-2 space-y-0.5">
      {steps.map((s) =>
        s.kind === "tool" ? (
          <ToolRow key={s.key} t={s} />
        ) : (
          <li key={s.key} className="px-2 pt-2.5 pb-1 first:pt-1">
            <Markdown className="text-[13.5px] text-faint">{s.text}</Markdown>
          </li>
        ),
      )}
    </ol>
  );
}

function ToolRow({ t }: { t: ToolItem }) {
  const [open, setOpen] = useState(false);
  const failed = t.done && t.ok === false;
  const body = t.output?.trim();
  const Icon = (t.toolKind && ICONS[t.toolKind]) ?? Search;
  return (
    <li>
      <button
        onClick={() => body && setOpen(!open)}
        aria-expanded={body ? open : undefined}
        className="group/row flex w-full items-center gap-2.5 rounded-lg px-2 py-1 text-left hover:bg-sunken"
      >
        <span className={cx("shrink-0", failed ? "text-bad" : "text-faint")}>
          <Icon className="h-3.5 w-3.5" />
        </span>
        <span className="shrink-0 text-[13.5px] text-muted">{t.label}</span>
        {body && (
          <Chevron
            className={cx(
              "-mx-1 h-3 w-3 shrink-0 text-faint transition",
              open ? "rotate-90" : "opacity-0 group-hover/row:opacity-100",
            )}
          />
        )}
        <span className="min-w-0 flex-1 truncate text-[13px] text-faint">{t.summary}</span>
        {t.ms != null && (
          <span className="shrink-0 text-[12px] text-faint tabular-nums">{fmtDuration(t.ms)}</span>
        )}
        {!t.done ? (
          <Spinner className="h-3.5 w-3.5 shrink-0 text-faint" />
        ) : failed ? (
          <X className="h-3.5 w-3.5 shrink-0 text-bad" />
        ) : (
          <Check className="h-3.5 w-3.5 shrink-0 text-faint" />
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

const ICONS: Record<ToolKind, typeof Search> = {
  search: Search,
  read: Doc,
  send: Message,
  write: Pencil,
  run: Monitor,
  schedule: Clock,
  deliver: Paperclip,
};
