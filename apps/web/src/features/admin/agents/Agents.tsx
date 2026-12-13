import { linkClick, navigate } from "@/app/router";
import { PixelAvatar } from "@/features/persona";
import { fmtTime } from "@/lib/format";
import { Button, Card, Empty, Failed, Loading } from "@/ui";
import { Chevron, Plus } from "@/ui/icons";

import { useAgents, useTools } from "../api";
import { useModels } from "../models/api";
import { Page } from "../Page";
import { AgentEditor } from "./AgentEditor";
import { abilitySummary, groupsOf } from "./tools";

export function Agents({ path }: { path: string }) {
  const id = path.match(/^\/admin\/agents\/([^/]+)/)?.[1];
  if (id) return <AgentEditor key={id} id={id === "new" ? null : id} />;
  return <AgentList />;
}

const href = (id: string) => `/admin/agents/${id}`;

function AgentList() {
  const { data: agents, error, refetch } = useAgents();
  const { data: catalog } = useTools();
  const { data: models } = useModels();
  const names = new Map(
    (models?.services ?? []).flatMap((s) => s.models.map((m) => [m.id, m.name] as const)),
  );
  const groups = groupsOf(catalog);

  return (
    <Page
      title="智能体"
      desc="每个智能体是一份配置：提示词决定它怎么说话，能力决定它能做什么"
      actions={
        <Button
          variant="primary"
          size="sm"
          icon={<Plus className="h-4 w-4" />}
          onClick={() => navigate(href("new"))}
        >
          新建智能体
        </Button>
      }
    >
      {error && !agents ? (
        <Failed error={error} onRetry={() => void refetch()} />
      ) : !agents ? (
        <Loading />
      ) : agents.length === 0 ? (
        <Card>
          <Empty>还没有智能体</Empty>
        </Card>
      ) : (
        <div className="grid gap-3 md:grid-cols-2">
          {agents.map((a) => {
            const model = a.modelId ? (names.get(a.modelId) ?? "已删除的模型") : "默认模型";
            const abilities = abilitySummary(a, groups) || "没有打开能力";
            return (
              <a
                key={a.id}
                href={href(a.id)}
                onClick={linkClick(href(a.id))}
                className="group flex items-start gap-3 rounded-2xl border border-line bg-panel p-5 shadow-soft transition hover:border-line-strong"
              >
                <PixelAvatar persona={a.persona} size={48} className="-my-1" />
                <div className="min-w-0 flex-1">
                  <div className="font-medium">{a.name}</div>
                  <div className="mt-0.5 line-clamp-2 text-sm text-muted">
                    {a.description || "（没有描述）"}
                  </div>
                  <div className="mt-3 text-[12.5px] text-muted">{abilities}</div>
                  <div className="mt-1 text-xs text-faint">
                    {model} · 更新于 {fmtTime(a.updatedAt)}
                  </div>
                </div>
                <Chevron className="mt-2.5 h-4 w-4 shrink-0 text-faint transition group-hover:text-muted" />
              </a>
            );
          })}
        </div>
      )}
    </Page>
  );
}
