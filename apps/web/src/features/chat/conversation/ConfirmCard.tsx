import { useState } from "react";

import { Badge, Button, Markdown, cx } from "@/ui";

import type { ConfirmItem } from "../blocks";
import { useChat } from "../store";
import type { ConfirmAction, ConfirmStatus } from "../types";

const STATUS: Record<
  ConfirmStatus,
  { text: string; tone: "warn" | "accent" | "neutral" | "ok" | "bad" }
> = {
  pending: { text: "等待你确认", tone: "warn" },
  confirmed: { text: "已确认，正在执行", tone: "accent" },
  cancelled: { text: "已取消", tone: "neutral" },
  expired: { text: "已过期", tone: "neutral" },
  done: { text: "已完成", tone: "ok" },
  failed: { text: "执行失败", tone: "bad" },
};

export function ConfirmCard({ item }: { item: ConfirmItem }) {
  const decide = useChat((s) => s.decide);
  const [busy, setBusy] = useState<string | null>(null);
  const { id, status, items } = item;
  const many = items.length > 1;
  const pending = status === "pending";
  const failed = items.filter((x) => x.status === "failed").length;

  async function click(decision: "confirmed" | "cancelled") {
    setBusy(decision);
    try {
      await decide(id, decision);
    } finally {
      setBusy(null);
    }
  }

  return (
    <div
      className={cx(
        "overflow-hidden rounded-2xl border",
        pending
          ? "border-warn/40 shadow-[0_0_0_4px_color-mix(in_srgb,var(--warn)_7%,transparent)]"
          : "border-line",
      )}
    >
      <div className="flex items-center justify-between gap-3 border-b border-line px-4 py-2.5">
        <span className="text-[14px] font-medium">
          {many ? `${items.length} 项操作` : items[0].title}
        </span>
        <Badge tone={STATUS[status].tone}>
          {many && status === "failed" ? `${failed} 项执行失败` : STATUS[status].text}
        </Badge>
      </div>
      {many ? (
        <div className="divide-y divide-line">
          {items.map((x) => (
            <OneOfMany key={x.callId} action={x} />
          ))}
        </div>
      ) : (
        <>
          <Markdown className="px-4 py-3 text-[14.5px]">{items[0].body}</Markdown>
          {items[0].detail && (
            <div className="border-t border-line px-4 py-2 text-xs text-muted">
              {items[0].detail}
            </div>
          )}
        </>
      )}
      {pending && (
        <div className="flex items-center justify-end gap-2 border-t border-line bg-sunken/50 px-4 py-2.5">
          <span className="mr-auto text-xs text-faint">10 分钟内不处理会自动取消</span>
          <Button size="sm" onClick={() => void click("cancelled")} disabled={!!busy}>
            {many ? "全部取消" : "取消"}
          </Button>
          <Button
            size="sm"
            variant="primary"
            onClick={() => void click("confirmed")}
            loading={busy === "confirmed"}
            disabled={!!busy}
          >
            {many ? "全部执行" : "确认执行"}
          </Button>
        </div>
      )}
    </div>
  );
}

/** 卡片里有几项操作时的一项，各有各的执行结果。 */
function OneOfMany({ action }: { action: ConfirmAction }) {
  return (
    <div className="px-4 py-3">
      <div className="flex items-center justify-between gap-3">
        <span className="text-[13px] font-medium text-muted">{action.title}</span>
        {action.status && (
          <Badge tone={STATUS[action.status].tone}>{STATUS[action.status].text}</Badge>
        )}
      </div>
      <Markdown className="mt-1.5 text-[14.5px]">{action.body}</Markdown>
      {action.detail && <div className="mt-1.5 text-xs text-muted">{action.detail}</div>}
    </div>
  );
}
