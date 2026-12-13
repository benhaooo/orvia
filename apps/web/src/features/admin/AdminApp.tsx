import type { ReactNode } from "react";

import { linkClick } from "@/app/router";
import type { Me } from "@/features/auth";
import { AppFrame, useFrame } from "@/layout/AppFrame";
import { cx } from "@/ui";
import {
  Blocks,
  Book,
  Bot,
  Chart,
  Clock,
  Cpu,
  Lock,
  Monitor,
  Orbit,
  Plug,
  Shield,
  Users,
} from "@/ui/icons";

import { Agents } from "./agents/Agents";
import { Atlas } from "./atlas/Atlas";
import { Audit } from "./audit/Audit";
import { Connectors } from "./connectors/Connectors";
import { Integrations } from "./integrations/Integrations";
import { Members } from "./members/Members";
import { Models } from "./models/Models";
import { Overview } from "./overview/Overview";
import { Sandbox } from "./sandbox/Sandbox";
import { SignIn } from "./signin/SignIn";
import { Skills } from "./skills/Skills";
import { AdminTasks } from "./tasks/AdminTasks";

const NAV = [
  { to: "/admin", label: "概览", icon: Chart, page: () => <Overview /> },
  { to: "/admin/atlas", label: "全景", icon: Orbit, page: () => <Atlas /> },
  {
    to: "/admin/agents",
    label: "智能体",
    icon: Bot,
    page: (_me: Me, path: string) => <Agents path={path} />,
  },
  { to: "/admin/models", label: "模型", icon: Cpu, page: () => <Models /> },
  { to: "/admin/tasks", label: "定时任务", icon: Clock, page: () => <AdminTasks /> },
  { to: "/admin/audit", label: "审计日志", icon: Shield, page: () => <Audit /> },
  {
    to: "/admin/members",
    label: "成员",
    icon: Users,
    page: (me: Me, _path: string) => <Members me={me} />,
  },
  { to: "/admin/sign-in", label: "登录方式", icon: Lock, page: () => <SignIn /> },
  {
    to: "/admin/connectors",
    label: "连接器",
    icon: Blocks,
    page: (_me: Me, path: string) => <Connectors path={path} />,
  },
  {
    to: "/admin/skills",
    label: "技能",
    icon: Book,
    page: (_me: Me, path: string) => <Skills path={path} />,
  },
  { to: "/admin/sandbox", label: "沙箱", icon: Monitor, page: () => <Sandbox /> },
  {
    to: "/admin/integrations",
    label: "接入",
    icon: Plug,
    page: (_me: Me, path: string) => <Integrations path={path} />,
  },
];

export function AdminApp({
  me,
  path,
  rail,
  mobileNav,
}: {
  me: Me;
  path: string;
  rail: ReactNode;
  mobileNav: ReactNode;
}) {
  const current = NAV.findLast((n) => path === n.to || path.startsWith(n.to + "/")) ?? NAV[0];
  return (
    <AppFrame rail={rail} sidebar={<AdminSidebar current={current.to} footer={mobileNav} />}>
      {current.page(me, path)}
    </AppFrame>
  );
}

function AdminSidebar({ current, footer }: { current: string; footer: ReactNode }) {
  const frame = useFrame();
  return (
    <>
      <div className="flex h-[58px] shrink-0 items-center px-4">
        <span className="text-[17px] font-semibold tracking-tight">管理后台</span>
      </div>
      <nav className="min-h-0 flex-1 space-y-px overflow-y-auto px-2 py-1">
        {NAV.map(({ to, label, icon: Icon }) => (
          <a
            key={to}
            href={to}
            onClick={(e) => {
              linkClick(to)(e);
              frame.closeDrawer();
            }}
            className={cx(
              "relative flex items-center gap-2.5 rounded-lg px-3 py-2 text-[14px]",
              to === current ? "bg-hover font-medium text-fg" : "text-fg/80 hover:bg-hover/70",
            )}
          >
            {to === current && (
              <span className="absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-full bg-accent" />
            )}
            <Icon className={cx("h-4 w-4", to === current ? "text-fg" : "text-muted")} />
            {label}
          </a>
        ))}
      </nav>
      {footer}
    </>
  );
}
