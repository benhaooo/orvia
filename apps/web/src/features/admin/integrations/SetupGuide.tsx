import type { ReactNode } from "react";

import { Card, CopyButton } from "@/ui";
import { External } from "@/ui/icons";

import type { Edition, FeishuDetail } from "./types";

export function SetupGuide({ setup, edition }: { setup: FeishuDetail["setup"]; edition: Edition }) {
  const consoleUrl = `https://open.${edition === "lark" ? "larksuite.com" : "feishu.cn"}/app`;
  // 仅包含当前已开启飞书工具所需的用户权限（由服务端汇总计算）。
  const userScopes = setup.userScopes;
  return (
    <Card className="p-6">
      <ol className="space-y-7">
        <Step n={1} title="创建企业自建应用，添加「机器人」能力">
          <a
            href={consoleUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 text-accent hover:underline"
          >
            打开开放平台 <External className="h-3.5 w-3.5" />
          </a>
        </Step>
        <Step
          n={2}
          title="权限管理 · 应用身份权限"
          copy={setup.appScopes.map((s) => s.scope).join(",")}
        >
          <ScopeList scopes={setup.appScopes} />
        </Step>
        <Step n={3} title="权限管理 · 用户身份权限" copy={userScopes.map((s) => s.scope).join(",")}>
          <p className="mb-2">员工授权后，技能以员工本人的权限调用。和「配置」里勾选的保持一致：</p>
          <ScopeList scopes={userScopes} />
        </Step>
        <Step n={4} title="安全设置 → 重定向 URL">
          <Value value={setup.redirectUrl} />
        </Step>
        <Step n={5} title="事件与回调：订阅方式都选「使用长连接接收事件」">
          <p className="mb-2">保存订阅时服务要在运行（启用飞书接入后长连接会自动建立）。</p>
          <ul className="space-y-1.5">
            {setup.events.map((e) => (
              <li key={e.key} className="flex items-center gap-2">
                <span className="w-9 shrink-0 text-faint">{e.kind}</span>
                <span>{e.name}</span>
                <code className="rounded-md bg-sunken px-1.5 py-0.5 font-mono text-[12px]">
                  {e.key}
                </code>
              </li>
            ))}
          </ul>
        </Step>
        <Step n={6} title="创建版本并发布">
          可用范围先选自己或测试的同事，确认没问题再扩大。
        </Step>
        <Step n={7} title="回到这里，在「配置」里填 App ID 和 App Secret，测试连接后保存">
          保存后几秒内机器人上线，「运行状况」里能看到连接和事件是否正常。
        </Step>
      </ol>
    </Card>
  );
}

function Step({
  n,
  title,
  copy,
  children,
}: {
  n: number;
  title: string;
  copy?: string;
  children: ReactNode;
}) {
  return (
    <li className="flex gap-4">
      <span className="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-fg text-[13px] font-semibold text-panel">
        {n}
      </span>
      <div className="min-w-0 flex-1 pt-0.5">
        <div className="flex items-center gap-2">
          <span className="text-[14.5px] font-medium">{title}</span>
          {copy && <CopyButton value={copy} label="复制全部权限" className="h-7 w-7" />}
        </div>
        <div className="mt-2 text-[13.5px] leading-relaxed text-muted">{children}</div>
      </div>
    </li>
  );
}

function ScopeList({ scopes }: { scopes: FeishuDetail["setup"]["appScopes"] }) {
  return (
    <ul className="space-y-1">
      {scopes.map((s) => (
        <li key={s.scope} className="flex flex-wrap items-baseline gap-x-2">
          <code className="rounded-md bg-sunken px-1.5 py-0.5 font-mono text-[12px] text-fg">
            {s.scope}
          </code>
          <span>{s.label}</span>
        </li>
      ))}
    </ul>
  );
}

function Value({ value }: { value: string }) {
  return (
    <div className="flex items-center gap-2 rounded-xl bg-sunken py-1.5 pr-1.5 pl-3.5">
      <span className="min-w-0 flex-1 truncate font-mono text-[13px] text-fg">{value}</span>
      <CopyButton value={value} />
    </div>
  );
}
