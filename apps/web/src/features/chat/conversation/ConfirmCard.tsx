import { useState } from "react";

import { Badge, Button, Markdown, cx } from "@/ui";

import type { ConfirmItem } from "../blocks";
import { useChat } from "../store";

const STATUS: Record<
  ConfirmItem["status"],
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
  const st = STATUS[item.status];
  const pending = item.status === "pending";

  async function click(decision: "confirmed" | "cancelled") {
    setBusy(decision);
    try {
      await decide(item.actionId, decision);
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
        <span className="text-[14px] font-medium">{item.title}</span>
        <Badge tone={st.tone}>{st.text}</Badge>
      </div>
      <Markdown className="px-4 py-3 text-[14.5px]">{item.body}</Markdown>
      {pending ? (
        <div className="flex items-center justify-end gap-2 border-t border-line bg-sunken/50 px-4 py-2.5">
          <span className="mr-auto text-xs text-faint">10 分钟内不处理会自动取消</span>
          <Button size="sm" onClick={() => void click("cancelled")} disabled={!!busy}>
            取消
          </Button>
          <Button
            size="sm"
            variant="primary"
            onClick={() => void click("confirmed")}
            loading={busy === "confirmed"}
            disabled={!!busy}
          >
            确认执行
          </Button>
        </div>
      ) : (
        item.detail && (
          <div className="border-t border-line px-4 py-2 text-xs text-muted">{item.detail}</div>
        )
      )}
    </div>
  );
}
