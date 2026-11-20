import { Badge, Card, Switch, Tooltip, toast } from "@/ui";
import { useSaveAgent } from "../api";
import type { Agent } from "../types";
import type { SkillGroup } from "./types";

/** What connecting Feishu lets agents do: each skill, the permissions it needs, its use, and which agents have it. */
export function Skills({ groups, agents }: { groups: SkillGroup[]; agents: Agent[] }) {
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

  return (
    <div className="space-y-5">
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
                    {t.sideEffect && <Badge tone="warn">执行前需确认</Badge>}
                    {t.identity !== "—" && <Badge>以{t.identity}身份</Badge>}
                  </div>
                  <p className="mt-1 text-[13px] text-muted">{t.description}</p>
                  {t.userScopes.length > 0 && (
                    <div className="mt-2 flex flex-wrap gap-1.5">
                      {t.userScopes.map((s) => {
                        const missing = t.missingScopes.includes(s);
                        return (
                          <Tooltip key={s} content={missing ? "员工授权范围里没有这项权限，到「配置」里勾选" : "已在员工授权范围里"}>
                            <span className={missing ? "rounded-md bg-warn/10 px-1.5 py-0.5 font-mono text-[11.5px] text-warn" : "rounded-md bg-sunken px-1.5 py-0.5 font-mono text-[11.5px] text-muted"}>
                              {s}
                            </span>
                          </Tooltip>
                        );
                      })}
                    </div>
                  )}
                </div>
                <div className="w-[88px] shrink-0 text-right">
                  <div className="text-[15px] font-semibold tabular-nums">{t.calls}</div>
                  <div className="text-[11.5px] text-faint">近 30 天调用{t.errors ? ` · ${t.errors} 失败` : ""}</div>
                </div>
                <div className="flex w-[200px] shrink-0 flex-col gap-2">
                  {t.agents.map((a) => (
                    <label key={a.id} className="flex items-center justify-between gap-3 text-[13px]">
                      <span className="truncate text-muted">{a.name}</span>
                      <Switch label={`在「${a.name}」中启用${t.label}`} checked={a.enabled} onChange={(v) => void toggle(a.id, t.name, v)} />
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
