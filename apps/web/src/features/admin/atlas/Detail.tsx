import type { ReactNode } from "react";

import { linkClick } from "@/app/router";
import { fmtNum, fmtTime, pct } from "@/lib/format";
import { Avatar, Badge, cx } from "@/ui";
import { Chevron } from "@/ui/icons";

import type { LNode } from "./layout";
import { ICONS } from "./NodeView";
import type { AtlasData } from "./types";

export interface Call {
  key: string;
  at: string;
  userId: string | null;
  tool: string;
  ok: boolean;
}

const ENTRY_TEXT: Record<string, string> = {
  feishu_p2p: "员工在飞书里私聊机器人提问。",
  feishu_group: "在飞书群里 @机器人，回答所有群成员都能看到。",
  web: "在网页端对话，也可以从网页给飞书群和同事发消息。",
  scheduled: "员工设置的定时任务，到点自动运行，结果留在网页，也可以发到飞书。",
};

export function Detail({
  node,
  data,
  calls,
  range,
}: {
  node: LNode;
  data: AtlasData;
  calls: Call[];
  range: string;
}) {
  if (node.kind === "core") {
    return (
      <>
        <Head kicker="智能体中枢" title="Orvia" mark={<CoreMark />} />
        <Text>
          所有请求都经过这里：理解问题，决定要用哪些资源，以提问人自己的权限去取，再把结果整理成答案。
        </Text>
        <Tiles
          items={[
            [`对话 · ${range}`, fmtNum(data.totals.runs)],
            ["资源调用", fmtNum(data.totals.toolCalls)],
            ["模型用量", fmtNum(data.totals.tokens)],
          ]}
        />
        <Section title="智能体">
          {data.agents.map((a) => (
            <Row key={a.id} left={a.name} right={`${a.tools} 个工具`} />
          ))}
        </Section>
        <More to="/admin/agents">管理智能体</More>
      </>
    );
  }

  if (node.kind === "resource") {
    const r = data.resources.find((x) => `r:${x.id}` === node.id)!;
    const Icon = ICONS[r.icon];
    const mark = (
      <span
        className={cx(
          "grid h-10 w-10 place-items-center rounded-xl",
          r.connected ? "bg-accent-soft text-accent" : "bg-sunken text-faint",
        )}
      >
        <Icon className="h-5 w-5" />
      </span>
    );
    if (!r.connected) {
      return (
        <>
          <Head kicker="可接入" title={r.label} mark={mark} />
          <Text>{r.description}</Text>
          <p className="mt-4 rounded-xl border border-dashed border-line-strong px-3.5 py-3 text-[13px] leading-relaxed text-muted">
            接入后，它会作为新的资源连到中枢上，所有智能体都可以按需启用，同样受权限和审计约束。
          </p>
        </>
      );
    }
    const recent = calls
      .filter((c) => r.tools.includes(c.tool))
      .slice(-8)
      .toReversed();
    return (
      <>
        <Head kicker="已接入" title={r.label} mark={mark} />
        <Text>{r.description}</Text>
        <Tiles
          items={[
            [`调用 · ${range}`, fmtNum(r.calls)],
            ["成功率", pct(r.calls - r.errors, r.calls)],
          ]}
        />
        {r.identity && (
          <div className="mt-4 rounded-xl bg-sunken px-3.5 py-3 text-[13px] leading-relaxed">
            <div className="mb-1 text-[12px] text-faint">权限</div>
            {r.identity}
          </div>
        )}
        <Section title="能力">
          {r.toolStats.map((t) => (
            <Row
              key={t.name}
              left={t.label}
              right={t.enabled ? `${t.calls} 次` : "未启用"}
              muted={!t.enabled}
            />
          ))}
        </Section>
        {recent.length > 0 && (
          <Section title="最近调用">
            {recent.map((c) => (
              <Row
                key={c.key}
                left={`${data.names[c.userId ?? ""] ?? "成员"} · ${data.toolLabels[c.tool] ?? c.tool}`}
                right={fmtTime(c.at)}
                bad={!c.ok}
              />
            ))}
          </Section>
        )}
        <More to="/admin/audit">查看审计日志</More>
      </>
    );
  }

  if (node.kind === "entry") {
    const id = node.id.slice(2);
    const e = data.entries.find((x) => x.id === id)!;
    const flows = data.flows.filter((f) => f.entry === id);
    const total = data.entries.reduce((a, x) => a + x.runs, 0);
    const Icon = ICONS[e.icon];
    return (
      <>
        <Head
          kicker="入口"
          title={e.label}
          mark={
            <span className="grid h-10 w-10 place-items-center rounded-full bg-sunken text-muted">
              <Icon className="h-5 w-5" />
            </span>
          }
        />
        <Text>{ENTRY_TEXT[id]}</Text>
        <Tiles
          items={[
            [`对话 · ${range}`, fmtNum(e.runs)],
            ["占比", pct(e.runs, total)],
            ["使用人数", String(new Set(flows.map((f) => f.userId)).size)],
          ]}
        />
      </>
    );
  }

  const userId = node.id.slice(2);
  const mark = <Avatar name={node.label} src={node.avatarUrl} className="h-10 w-10 text-xs" />;
  if (userId === "others" || userId.startsWith("demo-")) {
    return (
      <>
        <Head kicker="成员" title={node.label} mark={mark} />
        <Text>{userId === "others" ? "其余成员的使用合并显示在这里。" : "演示用的示例成员。"}</Text>
        <More to="/admin/members">查看全部成员</More>
      </>
    );
  }
  const flows = data.flows.filter((f) => f.userId === userId).toSorted((a, b) => b.runs - a.runs);
  const theirs = calls.filter((c) => c.userId === userId);
  const byTool = new Map<string, number>();
  for (const c of theirs) byTool.set(c.tool, (byTool.get(c.tool) ?? 0) + 1);
  return (
    <>
      <Head kicker="成员" title={node.label} mark={mark} />
      <Tiles
        items={[
          [`对话 · ${range}`, fmtNum(flows.reduce((a, f) => a + f.runs, 0))],
          ["资源调用", fmtNum(theirs.length)],
        ]}
      />
      <Section title="从哪里来">
        {flows.map((f) => (
          <Row
            key={f.entry}
            left={data.entries.find((e) => e.id === f.entry)?.label ?? f.entry}
            right={`${f.runs} 次`}
          />
        ))}
      </Section>
      {byTool.size > 0 && (
        <Section title="常用能力">
          {[...byTool]
            .toSorted((a, b) => b[1] - a[1])
            .slice(0, 6)
            .map(([t, n]) => (
              <Row key={t} left={data.toolLabels[t] ?? t} right={`${n} 次`} />
            ))}
        </Section>
      )}
    </>
  );
}

function CoreMark() {
  return (
    <span className="grid h-10 w-10 place-items-center rounded-xl bg-fg text-panel">
      <svg viewBox="0 0 32 32" className="h-5 w-5">
        <circle cx="15" cy="17" r="8" fill="none" stroke="currentColor" strokeWidth="3.4" />
        <circle cx="22.5" cy="9.5" r="3.2" fill="currentColor" />
      </svg>
    </span>
  );
}

function Head({ kicker, title, mark }: { kicker: string; title: string; mark: ReactNode }) {
  return (
    <div className="flex items-center gap-3">
      {mark}
      <div className="min-w-0">
        <Badge className="mb-1">{kicker}</Badge>
        <div className="truncate text-[17px] font-semibold tracking-tight">{title}</div>
      </div>
    </div>
  );
}

const Text = ({ children }: { children: ReactNode }) => (
  <p className="mt-3 text-[13.5px] leading-relaxed text-muted">{children}</p>
);

function Tiles({ items }: { items: [string, string][] }) {
  return (
    <div
      className="mt-4 grid gap-2"
      style={{ gridTemplateColumns: `repeat(${items.length}, minmax(0, 1fr))` }}
    >
      {items.map(([k, v]) => (
        <div key={k} className="rounded-xl bg-sunken px-3 py-2.5">
          <div className="truncate text-[16px] font-semibold tabular-nums">{v}</div>
          <div className="mt-0.5 truncate text-[12px] text-faint">{k}</div>
        </div>
      ))}
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="mt-5">
      <div className="mb-1 text-[12px] font-medium tracking-[0.08em] text-faint">{title}</div>
      <div className="divide-y divide-line">{children}</div>
    </div>
  );
}

function Row({
  left,
  right,
  muted,
  bad,
}: {
  left: string;
  right: string;
  muted?: boolean;
  bad?: boolean;
}) {
  return (
    <div className="flex items-baseline justify-between gap-3 py-2 text-[13.5px]">
      <span className={cx("truncate", muted && "text-faint")}>
        {bad && (
          <span className="mr-1.5 inline-block h-1.5 w-1.5 rounded-full bg-bad align-middle" />
        )}
        {left}
      </span>
      <span className="shrink-0 text-[12.5px] text-faint tabular-nums">{right}</span>
    </div>
  );
}

function More({ to, children }: { to: string; children: ReactNode }) {
  return (
    <a
      href={to}
      onClick={linkClick(to)}
      className="mt-6 inline-flex items-center gap-1 text-[13.5px] text-accent hover:underline"
    >
      {children}
      <Chevron className="h-3.5 w-3.5" />
    </a>
  );
}
