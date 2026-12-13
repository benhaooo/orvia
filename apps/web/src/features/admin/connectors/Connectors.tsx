import { useState } from "react";

import { linkClick } from "@/app/router";
import { fmtNum } from "@/lib/format";
import { Badge, Button, Card, Loading, cx } from "@/ui";
import { Blocks, Chevron, Plus } from "@/ui/icons";

import { useConnectors } from "../api";
import { Page } from "../Page";
import { AddSheet } from "./AddSheet";
import { ConnectorPage } from "./ConnectorPage";
import { ConnectorMark } from "./marks";
import { ConnectorStatus } from "./parts";
import { AUTH_SHORT, type Connector } from "./types";

export function Connectors({ path }: { path: string }) {
  const id = path.match(/^\/admin\/connectors\/([0-9a-f-]{36})/)?.[1];
  if (id) return <ConnectorPage id={id} />;
  return <ConnectorList />;
}

function ConnectorList() {
  const { data } = useConnectors();
  const [adding, setAdding] = useState(false);
  const [sheet, setSheet] = useState(0);
  const startAdding = () => {
    setSheet((n) => n + 1);
    setAdding(true);
  };

  return (
    <Page
      title="连接器"
      desc="把公司已有的系统通过 MCP 协议接进来，智能体就能查询和操作它们。每个连接器决定以谁的身份访问、开放哪些工具、谁能用。"
      actions={
        <Button
          variant="primary"
          size="sm"
          icon={<Plus className="h-4 w-4" />}
          onClick={startAdding}
        >
          添加连接器
        </Button>
      }
    >
      {!data ? (
        <Loading />
      ) : data.length === 0 ? (
        <Card className="px-6 py-12 text-center">
          <span className="mx-auto grid h-12 w-12 place-items-center rounded-2xl bg-accent-soft text-accent">
            <Blocks className="h-6 w-6" />
          </span>
          <div className="mt-4 text-[15px] font-medium">还没有连接器</div>
          <p className="mx-auto mt-1.5 max-w-md text-[13.5px] leading-relaxed text-muted">
            接入 CRM、工单、ERP 或公司自建的系统，也可以从 Notion、Jira、GitHub 等常用服务开始。
          </p>
          <Button
            variant="primary"
            className="mt-5"
            icon={<Plus className="h-4 w-4" />}
            onClick={startAdding}
          >
            添加连接器
          </Button>
        </Card>
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          {data.map((c) => (
            <ConnectorCard key={c.id} c={c} />
          ))}
        </div>
      )}
      <AddSheet key={sheet} open={adding} onClose={() => setAdding(false)} />
    </Page>
  );
}

function ConnectorCard({ c }: { c: Connector }) {
  const to = `/admin/connectors/${c.id}`;
  const s = c.stats!;
  return (
    <a href={to} onClick={linkClick(to)} className="block">
      <Card
        className={cx(
          "flex h-full flex-col p-5 transition hover:border-line-strong",
          !c.enabled && "bg-panel/60 shadow-none",
        )}
      >
        <div className="flex items-start gap-3.5">
          <ConnectorMark template={c.template} iconUrl={c.iconUrl} muted={!c.enabled} />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[15px] font-semibold">{c.name}</span>
              {c.kind !== "mcp" && <Badge>内置</Badge>}
              <ConnectorStatus c={c} />
              {(s.newTools > 0 || c.toolsChanged) && <Badge tone="accent">工具有变化</Badge>}
            </div>
            <p className="mt-1 line-clamp-2 text-[13.5px] leading-relaxed text-muted">
              {c.description || c.url.replace(/\?.*$/, "")}
            </p>
          </div>
          <Chevron className="mt-1 h-4 w-4 shrink-0 text-faint" />
        </div>
        <div className="mt-5 grid grid-cols-3 gap-3 rounded-xl bg-sunken px-4 py-3">
          <Mini label="身份方式" value={AUTH_SHORT[c.auth]} />
          <Mini label="已启用工具" value={`${s.enabledTools} / ${s.toolCount}`} />
          <Mini label="近 7 天调用" value={fmtNum(s.calls7d)} />
        </div>
      </Card>
    </a>
  );
}

function Mini({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <div className="truncate text-[14px] font-semibold tabular-nums">{value}</div>
      <div className="mt-1 truncate text-[12px] text-faint">{label}</div>
    </div>
  );
}
