import { useEffect, useState } from "react";
import { fmtTime } from "@/lib/format";
import { Badge, Button, Card, Checkbox, Empty, Field, Input, Loading, Sheet, Textarea, cx, toast } from "@/ui";
import { Bot, Plus } from "@/ui/icons";
import { useAgents, useSaveAgent, useTools } from "../api";
import { Page } from "../Page";
import type { Agent, ToolInfo } from "../types";

type Draft = Pick<Agent, "name" | "description" | "systemPrompt" | "tools"> & { id?: string };

const NEW_AGENT: Draft = { name: "", description: "", systemPrompt: "", tools: ["current_time", "search_docs", "read_doc"] };

export function Agents() {
  const { data: agents } = useAgents();
  const { data: tools = [] } = useTools();
  const [draft, setDraft] = useState<Draft | null>(null);

  return (
    <Page
      title="智能体"
      desc="每个智能体是一份配置：提示词决定它怎么说话，工具决定它能做什么"
      actions={
        <Button variant="primary" size="sm" icon={<Plus className="h-4 w-4" />} onClick={() => setDraft({ ...NEW_AGENT, systemPrompt: agents?.[0]?.systemPrompt ?? "" })}>
          新建智能体
        </Button>
      }
    >
      {!agents ? (
        <Loading />
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          {agents.length === 0 && (
            <Card>
              <Empty>还没有智能体</Empty>
            </Card>
          )}
          {agents.map((a) => (
            <Card key={a.id} className="flex flex-col p-5">
              <div className="flex items-start gap-3">
                <span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-accent-soft text-accent">
                  <Bot className="h-5 w-5" />
                </span>
                <div className="min-w-0 flex-1">
                  <div className="font-medium">{a.name}</div>
                  <div className="mt-0.5 line-clamp-2 text-sm text-muted">{a.description || "（没有描述）"}</div>
                </div>
              </div>
              <div className="mt-4 flex flex-wrap gap-1.5">
                {a.tools.length === 0 && <span className="text-xs text-faint">没有启用工具</span>}
                {a.tools.map((t) => {
                  const info = tools.find((x) => x.name === t);
                  return (
                    <Badge key={t} tone={info?.sideEffect ? "warn" : "neutral"}>
                      {info?.label ?? t}
                    </Badge>
                  );
                })}
              </div>
              <div className="mt-auto flex items-center justify-between pt-5 text-xs text-faint">
                <span>更新于 {fmtTime(a.updatedAt)}</span>
                <Button size="sm" onClick={() => setDraft(a)}>
                  编辑
                </Button>
              </div>
            </Card>
          ))}
        </div>
      )}

      <Editor
        draft={draft}
        tools={tools}
        onClose={() => setDraft(null)}
        onSaved={() => {
          setDraft(null);
          toast("已保存");
        }}
      />
    </Page>
  );
}

function Editor({ draft, tools, onClose, onSaved }: { draft: Draft | null; tools: ToolInfo[]; onClose: () => void; onSaved: () => void }) {
  const [d, setD] = useState<Draft | null>(draft);
  const saveAgent = useSaveAgent();
  const { reset } = saveAgent;
  useEffect(() => {
    setD(draft);
    reset();
  }, [draft, reset]);
  const error = saveAgent.error?.message ?? null;
  const saving = saveAgent.isPending;

  function save() {
    if (!d) return;
    saveAgent.mutate({ id: d.id, name: d.name, description: d.description, systemPrompt: d.systemPrompt, tools: d.tools }, { onSuccess: onSaved });
  }

  const toggle = (name: string, on: boolean) => setD((x) => x && { ...x, tools: on ? [...x.tools, name] : x.tools.filter((t) => t !== name) });

  return (
    <Sheet
      open={!!draft}
      onOpenChange={(o) => !o && onClose()}
      title={draft?.id ? `编辑「${draft.name}」` : "新建智能体"}
      description="提示词决定它怎么说话，工具决定它能做什么"
      footer={
        <>
          {error && <span className="mr-auto self-center text-sm text-bad">{error}</span>}
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" loading={saving} onClick={save}>
            保存
          </Button>
        </>
      }
    >
      {d && (
        <div className="space-y-5">
          <Field label="名称">
            <Input value={d.name} onChange={(e) => setD({ ...d, name: e.target.value })} maxLength={40} placeholder="比如：HR 助手" />
          </Field>
          <Field label="描述" hint="员工在网页里选智能体时看到">
            <Input value={d.description} onChange={(e) => setD({ ...d, description: e.target.value })} maxLength={200} placeholder="比如：回答考勤、报销、入职相关的问题" />
          </Field>
          <Field label="提示词" hint="告诉它是谁、怎么回答、有什么规矩">
            <Textarea value={d.systemPrompt} onChange={(e) => setD({ ...d, systemPrompt: e.target.value })} rows={12} className="font-mono text-[13px]" />
          </Field>
          <div>
            <div className="mb-1.5 text-[13px] font-medium">工具</div>
            <p className="mb-2.5 text-xs text-faint">标「需确认」的会影响别人，执行前要发起人确认</p>
            <div className="space-y-2">
              {tools.map((t) => {
                const on = d.tools.includes(t.name);
                return (
                  <label
                    key={t.name}
                    htmlFor={`tool-${t.name}`}
                    className={cx("flex cursor-pointer items-start gap-3 rounded-xl border px-3.5 py-3 transition", on ? "border-line-strong bg-sunken" : "border-line hover:bg-sunken/60")}
                  >
                    <Checkbox id={`tool-${t.name}`} checked={on} onChange={(v) => toggle(t.name, v)} className="mt-0.5" />
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-2 text-sm font-medium">
                        {t.label}
                        {t.sideEffect && <Badge tone="warn">需确认</Badge>}
                      </span>
                      <span className="mt-0.5 block text-xs leading-relaxed text-muted">
                        {t.description}
                        {t.identity !== "—" && ` · 以${t.identity}身份`}
                      </span>
                    </span>
                  </label>
                );
              })}
            </div>
          </div>
        </div>
      )}
    </Sheet>
  );
}
