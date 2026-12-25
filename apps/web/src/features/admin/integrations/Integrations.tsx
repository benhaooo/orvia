import { linkClick } from "@/app/router";
import { Avatar, Button, Card, CopyButton, Loading, cx } from "@/ui";
import { Chevron } from "@/ui/icons";

import { useIntegrations } from "../api";
import { Page } from "../Page";
import { FeishuPage } from "./FeishuPage";
import { PlatformMark, Stat, StatusBadge } from "./parts";
import type { PlatformSummary } from "./types";

export function Integrations({ path }: { path: string }) {
  if (path.startsWith("/admin/integrations/feishu"))
    return <FeishuPage first={path.endsWith("/tools") ? "tools" : "overview"} />;
  return <PlatformList />;
}

function PlatformList() {
  const { data } = useIntegrations();

  return (
    <Page
      title="接入"
      desc="员工从哪些平台使用智能体，每个平台带来哪些工具。连接、配置和健康状况都在这里。"
    >
      {!data ? (
        <Loading />
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          {data.platforms
            .filter((p) => p.available)
            .map((p) => (
              <PlatformCard key={p.id} p={p} />
            ))}
          <Card className="flex flex-col p-5">
            <div className="flex items-start gap-3.5">
              <PlatformMark id="web" />
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="text-[15px] font-semibold">网页端</span>
                  <StatusBadge status="connected" />
                </div>
                <p className="mt-1 text-[13.5px] leading-relaxed text-muted">
                  员工登录网页（登录方式在「登录方式」里设置），可以和任意智能体对话，也能看到在其他平台里的会话。
                </p>
              </div>
            </div>
            <div className="mt-4 flex items-center gap-2 rounded-xl bg-sunken py-1.5 pr-1.5 pl-3.5">
              <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{data.web.url}</span>
              <CopyButton value={data.web.url} label="复制网址" />
            </div>
          </Card>
          {data.platforms
            .filter((p) => !p.available)
            .map((p) => (
              <PlatformCard key={p.id} p={p} />
            ))}
        </div>
      )}
    </Page>
  );
}

function PlatformCard({ p }: { p: PlatformSummary }) {
  const to = `/admin/integrations/${p.id}`;
  const configured = p.status !== "not_configured" && p.status !== "unavailable";
  return (
    <Card className={cx("flex flex-col p-5", !p.available && "bg-panel/60 shadow-none")}>
      <div className="flex items-start gap-3.5">
        <PlatformMark id={p.id} muted={!p.available} />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className={cx("text-[15px] font-semibold", !p.available && "text-muted")}>
              {p.name}
            </span>
            <StatusBadge status={p.status} />
          </div>
          <p className="mt-1 text-[13.5px] leading-relaxed text-muted">{p.description}</p>
        </div>
      </div>

      {configured && p.stats && (
        <div className="mt-5 grid grid-cols-4 gap-3 rounded-xl bg-sunken px-4 py-3.5">
          <Stat label="近 7 天对话" value={p.stats.runs7d} />
          <Stat label="近 7 天使用人数" value={p.stats.people7d} />
          <Stat label="已授权员工" value={p.stats.authorized} />
          <Stat label="机器人所在群" value={p.stats.groups ?? "—"} />
        </div>
      )}

      {p.available && (
        <div className="mt-auto flex items-center gap-2.5 pt-5">
          {p.bot && (
            <span className="flex min-w-0 items-center gap-2 text-[13px] text-muted">
              <Avatar name={p.bot.name} src={p.bot.avatarUrl} className="h-6 w-6 text-[10px]" />
              <span className="truncate">机器人「{p.bot.name}」</span>
            </span>
          )}
          <a href={to} onClick={linkClick(to)} className="ml-auto">
            <Button size="sm" variant={configured ? "secondary" : "primary"} tabIndex={-1}>
              {configured ? "管理" : `接入${p.name}`}
              <Chevron className="h-3.5 w-3.5" />
            </Button>
          </a>
        </div>
      )}
    </Card>
  );
}
