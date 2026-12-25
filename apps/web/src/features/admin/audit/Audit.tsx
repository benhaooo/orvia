import { Fragment, useState } from "react";

import { KIND_LABEL } from "@/features/chat";
import { fmtTime } from "@/lib/format";
import { Card, Empty, Select } from "@/ui";
import { Chevron, Spinner } from "@/ui/icons";

import { useAudit, useTools } from "../api";
import { Page } from "../Page";
import type { AuditRow } from "../types";

export function Audit() {
  // 取值为具体工具名；"feishu" 表示全部飞书工具，"c:<slug>" 表示一个连接器的全部工具。
  const [filter, setFilter] = useState(() => {
    const q = new URLSearchParams(location.search);
    if (q.has("feishu")) return "feishu";
    const c = q.get("connector");
    return c ? `c:${c}` : "";
  });
  const [open, setOpen] = useState<string | null>(null);
  const { data: catalog } = useTools();
  const audit = useAudit(
    filter === "feishu"
      ? { feishu: "1" }
      : filter.startsWith("c:")
        ? { connector: filter.slice(2) }
        : { tool: filter },
  );
  const options = [
    { value: "all", label: "全部工具" },
    ...(catalog?.general ?? []).map((t) => ({ value: t.name, label: t.label })),
    ...(catalog?.feishu
      ? [
          { value: "feishu", label: "飞书（全部）" },
          ...catalog.feishu.map((t) => ({ value: t.name, label: `飞书 · ${t.label}` })),
        ]
      : []),
    ...(catalog?.connectors ?? []).flatMap((g) => [
      { value: `c:${g.slug}`, label: `${g.name}（全部）` },
      ...g.tools.map((t) => ({ value: t.name, label: `${g.name} · ${t.label}` })),
    ]),
  ];
  const rows = audit.data?.pages.flat();

  return (
    <Page
      title="审计日志"
      desc="智能体每次调用工具都会记录：谁发起的、做了什么、结果如何"
      actions={
        <Select
          size="sm"
          aria-label="按工具筛选"
          value={filter || "all"}
          onChange={(v) => setFilter(v === "all" ? "" : v)}
          options={options}
          className="min-w-[140px]"
        />
      }
    >
      <Card className="overflow-hidden">
        {!rows ? (
          <div className="grid h-40 place-items-center">
            <Spinner className="h-5 w-5 text-faint" />
          </div>
        ) : rows.length === 0 ? (
          <Empty>还没有记录</Empty>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[720px] text-sm">
              <thead>
                <tr className="border-b border-line text-left text-xs text-faint">
                  <th className="px-4 py-2.5 font-medium">时间</th>
                  <th className="px-4 py-2.5 font-medium">发起人</th>
                  <th className="px-4 py-2.5 font-medium">工具</th>
                  <th className="px-4 py-2.5 font-medium">内容</th>
                  <th className="px-4 py-2.5 font-medium">结果</th>
                  <th className="w-8">
                    <span className="sr-only">展开</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <Fragment key={r.id}>
                    <tr
                      onClick={() => setOpen(open === r.id ? null : r.id)}
                      className="cursor-pointer border-b border-line/60 last:border-0 hover:bg-sunken/50"
                    >
                      <td className="px-4 py-2.5 whitespace-nowrap text-muted tabular-nums">
                        {fmtTime(r.at)}
                      </td>
                      <td className="px-4 py-2.5 whitespace-nowrap">
                        {r.userName ?? "—"}
                        <span className="ml-1.5 text-xs text-faint">
                          {r.entry && KIND_LABEL[r.entry]}
                        </span>
                      </td>
                      <td className="px-4 py-2.5 whitespace-nowrap">{r.toolLabel}</td>
                      <td className="max-w-[320px] truncate px-4 py-2.5 text-muted">
                        {summary(r)}
                      </td>
                      <td className="px-4 py-2.5 whitespace-nowrap">
                        <span
                          className={`rounded-full px-2 py-0.5 text-xs ${r.isError ? "bg-bad/10 text-bad" : "bg-ok/10 text-ok"}`}
                        >
                          {r.isError ? "失败" : "成功"}
                        </span>
                        {r.durationMs != null && (
                          <span className="ml-2 text-xs text-faint tabular-nums">
                            {r.durationMs < 1000
                              ? `${r.durationMs} ms`
                              : `${(r.durationMs / 1000).toFixed(1)} s`}
                          </span>
                        )}
                      </td>
                      <td className="pr-3 text-faint">
                        <Chevron
                          className={`h-3.5 w-3.5 transition ${open === r.id ? "rotate-90" : ""}`}
                        />
                      </td>
                    </tr>
                    {open === r.id && (
                      <tr className="border-b border-line/60 bg-sunken/40">
                        <td colSpan={6} className="px-4 py-3">
                          <div className="grid gap-3 md:grid-cols-2">
                            <Detail label="参数" text={JSON.stringify(r.args, null, 2)} />
                            <Detail
                              label={`结果${r.agentName ? ` · ${r.agentName}` : ""}`}
                              text={r.output ?? ""}
                            />
                          </div>
                        </td>
                      </tr>
                    )}
                  </Fragment>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
      {audit.hasNextPage && (
        <div className="mt-4 flex justify-center">
          <button
            onClick={() => void audit.fetchNextPage()}
            disabled={audit.isFetchingNextPage}
            className="rounded-lg border border-line bg-panel px-4 py-2 text-sm text-muted hover:text-fg disabled:opacity-50"
          >
            {audit.isFetchingNextPage ? "加载中…" : "加载更多"}
          </button>
        </div>
      )}
    </Page>
  );
}

function summary(r: AuditRow): string {
  const a = (r.args ?? {}) as Record<string, any>;
  if (r.tool === "send_message")
    return `发给${a.to === "group" ? "群" : ""}「${a.name}」：${a.text}`;
  if (r.tool === "search_docs")
    return (
      [
        a.query && `搜索「${a.query}」`,
        a.mine && "我创建的",
        a.sort && a.sort !== "relevance" && a.sort,
      ]
        .filter(Boolean)
        .join(" · ") || "列出文档"
    );
  if (r.tool === "read_doc") return a.url ?? "";
  return Object.keys(a).length ? JSON.stringify(a) : "";
}

function Detail({ label, text }: { label: string; text: string }) {
  return (
    <div className="min-w-0">
      <div className="mb-1 text-xs text-faint">{label}</div>
      <pre className="max-h-56 overflow-auto rounded-lg border border-line bg-panel px-3 py-2 font-mono text-[12px] leading-relaxed break-all whitespace-pre-wrap">
        {text || "（空）"}
      </pre>
    </div>
  );
}
