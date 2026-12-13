import { linkClick } from "@/app/router";
import { Badge, Card, Switch, toast } from "@/ui";
import { Chevron } from "@/ui/icons";

import { useSaveAgent } from "../api";
import type { Agent } from "../types";
import type { SkillGroup } from "./types";

export function Skills({
  groups,
  agents,
  packId,
}: {
  groups: SkillGroup[];
  agents: Agent[];
  packId: string | null;
}) {
  const saveAgent = useSaveAgent();
  async function toggle(agentId: string, tool: string, on: boolean) {
    const agent = agents.find((a) => a.id === agentId);
    if (!agent) return;
    const tools = on ? [...new Set([...agent.tools, tool])] : agent.tools.filter((t) => t !== tool);
    try {
      await saveAgent.mutateAsync({ id: agentId, tools });
      toast(on ? `已为「${agent.name}」启用` : `已为「${agent.name}」关闭`);
    } catch (e) {
      toast((e as Error).message, "error");
    }
  }

  const packPage = packId ? `/admin/connectors/${packId}` : null;
  return (
    <div className="space-y-5">
      {packPage && (
        <p className="flex flex-wrap items-center gap-1 text-[13px] text-muted">
          飞书工具在连接器里统一管理：开关、给模型的补充说明。
          <a
            href={packPage}
            onClick={linkClick(packPage)}
            className="inline-flex items-center text-accent hover:underline"
          >
            去「连接器 → 飞书」
            <Chevron className="h-3.5 w-3.5" />
          </a>
        </p>
      )}
      {groups.map((g) => (
        <Card key={g.id} className="overflow-hidden">
          <div className="border-b border-line px-5 py-4">
            <div className="text-[15px] font-semibold">{g.name}</div>
            <p className="mt-0.5 text-[13px] text-muted">{g.description}</p>
          </div>
          <ul className="divide-y divide-line">
            {g.tools.map((t) => (
              <li key={t.name} className="flex flex-wrap items-start gap-x-6 gap-y-3 px-5 py-4">
                <div className="min-w-[240px] flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[14px] font-medium">{t.label}</span>
                    {!t.on && <Badge>已在连接器里关闭</Badge>}
                    {t.sideEffect && <Badge tone="warn">执行前需确认</Badge>}
                    {t.identity !== "—" && <Badge>以{t.identity}身份</Badge>}
                  </div>
                  <p className="mt-1 text-[13px] text-muted">{t.description}</p>
                  {t.userScopes.length > 0 && (
                    <div className="mt-2 flex flex-wrap gap-1.5">
                      {t.userScopes.map((s) => (
                        <span
                          key={s}
                          className="rounded-md bg-sunken px-1.5 py-0.5 font-mono text-[11.5px] text-muted"
                        >
                          {s}
                        </span>
                      ))}
                    </div>
                  )}
                </div>
                <div className="w-[88px] shrink-0 text-right">
                  <div className="text-[15px] font-semibold tabular-nums">{t.calls}</div>
                  <div className="text-[11.5px] text-faint">
                    近 30 天调用{t.errors ? ` · ${t.errors} 失败` : ""}
                  </div>
                </div>
                <div className="flex w-[200px] shrink-0 flex-col gap-2">
                  {t.agents.map((a) => (
                    <label
                      key={a.id}
                      className="flex items-center justify-between gap-3 text-[13px]"
                    >
                      <span className="truncate text-muted">{a.name}</span>
                      <Switch
                        label={`在「${a.name}」中启用${t.label}`}
                        checked={a.enabled}
                        onChange={(v) => void toggle(a.id, t.name, v)}
                      />
                    </label>
                  ))}
                </div>
              </li>
            ))}
          </ul>
        </Card>
      ))}
    </div>
  );
}
