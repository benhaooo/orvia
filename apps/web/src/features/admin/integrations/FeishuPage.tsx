import { useState } from "react";

import { linkClick } from "@/app/router";
import { PaneHeader } from "@/layout/PaneHeader";
import { queryClient } from "@/lib/query";
import { Avatar, Button, Card, Loading, Switch, Tabs, confirmDialog, toast } from "@/ui";
import { External, Refresh } from "@/ui/icons";

import { adminKeys, useAgents, useFeishu, useSaveFeishu, useTestFeishu } from "../api";
import { ConfigForm } from "./ConfigForm";
import { Checks, PlatformMark, Stat, StatusBadge } from "./parts";
import { SetupGuide } from "./SetupGuide";
import { Skills } from "./Skills";
import type { Check, FeishuDetail, PlatformStatus } from "./types";

type Tab = "overview" | "skills" | "config" | "guide";

export function FeishuPage() {
  const { data: d } = useFeishu();
  const { data: agents = [] } = useAgents();
  const saveFeishu = useSaveFeishu();
  const testFeishu = useTestFeishu();
  // 没选过 tab 时，还没配置就先看接入指南。
  const [picked, setPicked] = useState<Tab | null>(null);
  const tab = picked ?? (d?.configured === false ? "guide" : "overview");

  async function setEnabled(enabled: boolean) {
    if (
      !enabled &&
      !(await confirmDialog({
        title: "停用飞书接入？",
        body: "停用后机器人断开长连接，员工在飞书里发消息不再有回复。网页端不受影响。",
        confirmLabel: "停用",
        danger: true,
      }))
    )
      return;
    try {
      await saveFeishu.mutateAsync({ enabled });
      toast(enabled ? "已启用，正在连接飞书" : "已停用");
      // 启用后长连接会在几秒内建立，延迟刷新以展示最新连接状态。
      if (enabled)
        setTimeout(() => void queryClient.invalidateQueries({ queryKey: adminKeys.feishu }), 3000);
    } catch (e) {
      toast((e as Error).message, "error");
    }
  }

  function test() {
    testFeishu.mutate(
      {},
      {
        onSuccess: (r) =>
          toast(
            r.ok ? `凭证有效，机器人「${r.bot!.name}」` : `凭证没有通过：${r.error}`,
            r.ok ? "ok" : "error",
          ),
        onError: (e) => toast(e.message, "error"),
      },
    );
  }

  const status = d ? statusOf(d) : null;
  const consoleUrl = d?.config
    ? `https://open.${d.config.edition === "lark" ? "larksuite.com" : "feishu.cn"}/app/${d.config.appId}`
    : null;

  return (
    <>
      <PaneHeader
        title={
          <span className="flex items-center gap-1.5">
            <a
              href="/admin/integrations"
              onClick={linkClick("/admin/integrations")}
              className="font-normal text-muted hover:text-fg"
            >
              接入
            </a>
            <span className="font-normal text-faint">/</span>
            飞书
          </span>
        }
        meta={status && <StatusBadge status={status} />}
        actions={
          d?.config && (
            <label className="flex items-center gap-2 pr-1 text-[13px] text-muted">
              启用
              <Switch
                label="启用飞书接入"
                checked={d.config.enabled}
                onChange={(v) => void setEnabled(v)}
              />
            </label>
          )
        }
      />
      <div className="page-scroll min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-5xl px-5 py-7 md:px-8">
          {!d ? (
            <Loading />
          ) : (
            <>
              <Card className="p-5">
                <div className="flex flex-wrap items-center gap-4">
                  <PlatformMark id="feishu" size="h-12 w-12 text-[19px]" />
                  <div className="min-w-0 flex-1">
                    <div className="text-[17px] font-semibold tracking-tight">飞书</div>
                    {d.config ? (
                      <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] text-muted">
                        {d.bot && (
                          <span className="flex items-center gap-1.5">
                            <Avatar
                              name={d.bot.name}
                              src={d.bot.avatarUrl}
                              className="h-5 w-5 text-[9px]"
                            />
                            机器人「{d.bot.name}」
                          </span>
                        )}
                        <span className="font-mono text-[12.5px] text-faint">{d.config.appId}</span>
                        <span className="text-faint">
                          {d.config.edition === "lark" ? "Lark 国际版" : "飞书"}
                        </span>
                      </div>
                    ) : (
                      <div className="mt-1 text-[13px] text-muted">
                        还没有接入。按「接入指南」在飞书开放平台建好应用，再到「配置」里填写凭证。
                      </div>
                    )}
                  </div>
                  {d.config && (
                    <div className="flex gap-2">
                      {consoleUrl && (
                        <a href={consoleUrl} target="_blank" rel="noreferrer">
                          <Button
                            size="sm"
                            icon={<External className="h-3.5 w-3.5" />}
                            tabIndex={-1}
                          >
                            开放平台
                          </Button>
                        </a>
                      )}
                      <Button
                        size="sm"
                        icon={<Refresh className="h-3.5 w-3.5" />}
                        loading={testFeishu.isPending}
                        onClick={test}
                      >
                        测试连接
                      </Button>
                    </div>
                  )}
                </div>
                {d.stats && (
                  <div className="mt-5 grid grid-cols-2 gap-x-4 gap-y-4 border-t border-line pt-5 sm:grid-cols-5">
                    <Stat label="近 7 天对话" value={d.stats.runs7d} />
                    <Stat label="近 7 天使用人数" value={d.stats.people7d} />
                    <Stat label="已授权员工" value={d.stats.authorized} />
                    <Stat label="已关联成员" value={d.stats.linked} />
                    <Stat label="机器人所在群" value={d.stats.groups ?? "—"} />
                  </div>
                )}
              </Card>

              <div className="mt-6">
                <Tabs
                  value={tab}
                  onChange={setPicked}
                  tabs={[
                    ...(d.configured
                      ? [
                          {
                            value: "overview" as const,
                            label: "运行状况",
                            content: (
                              <Card className="overflow-hidden">
                                <Checks checks={d.checks} />
                              </Card>
                            ),
                          },
                        ]
                      : []),
                    {
                      value: "skills",
                      label: (
                        <>
                          技能{" "}
                          <span className="text-faint tabular-nums">
                            {d.skills.reduce((a, g) => a + g.tools.length, 0)}
                          </span>
                        </>
                      ),
                      content: <Skills groups={d.skills} agents={agents} packId={d.pack.id} />,
                    },
                    { value: "config", label: "配置", content: <ConfigForm detail={d} /> },
                    {
                      value: "guide",
                      label: "接入指南",
                      content: (
                        <SetupGuide setup={d.setup} edition={d.config?.edition ?? "feishu"} />
                      ),
                    },
                  ]}
                />
              </div>
            </>
          )}
        </div>
      </div>
    </>
  );
}

function statusOf(d: FeishuDetail): PlatformStatus {
  if (!d.configured) return "not_configured";
  if (d.config && !d.config.enabled) return "off";
  const has = (s: Check["state"]) => d.checks.some((c) => c.state === s);
  return has("error") ? "error" : has("warn") ? "attention" : "connected";
}
