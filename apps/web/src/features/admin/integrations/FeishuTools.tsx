import { useState } from "react";

import { linkClick } from "@/app/router";
import { Badge, Button, Card, Field, Switch, Textarea, toast } from "@/ui";

import { useSaveAgent, useSaveFeishuInstructions, useSaveFeishuTool } from "../api";
import type { Agent } from "../types";
import type { FeishuDetail, FeishuToolUse } from "./types";

const AUDIT = "/admin/audit?feishu=1";
const failed = (e: Error) => toast(e.message, "error");

export function FeishuTools({ detail, agents }: { detail: FeishuDetail; agents: Agent[] }) {
  return (
    <div className="space-y-5">
      <p className="text-[13px] text-muted">
        关掉的工具，所有智能体都用不了。员工授权时要哪些飞书权限，跟着开着的工具走。
        <a href={AUDIT} onClick={linkClick(AUDIT)} className="ml-1 text-accent hover:underline">
          查看审计日志
        </a>
      </p>
      {detail.toolGroups.map((g) => (
        <Card key={g.name} className="overflow-hidden">
          <div className="border-b border-line px-5 py-4">
            <div className="text-[15px] font-semibold">{g.name}</div>
            <p className="mt-0.5 text-[13px] text-muted">{g.description}</p>
          </div>
          <ul className="divide-y divide-line">
            {g.tools.map((t) => (
              <Tool key={t.name} t={t} agents={agents} />
            ))}
          </ul>
        </Card>
      ))}
      <Instructions key={detail.instructions} detail={detail} />
    </div>
  );
}

function Tool({ t, agents }: { t: FeishuToolUse; agents: Agent[] }) {
  const saveTool = useSaveFeishuTool();
  const saveAgent = useSaveAgent();

  function toggle(enabled: boolean) {
    saveTool.mutate(
      { name: t.name, enabled, note: t.note },
      {
        onSuccess: () => toast(enabled ? `已打开「${t.label}」` : `已关闭「${t.label}」`),
        onError: failed,
      },
    );
  }

  function toggleFor(a: Agent, on: boolean) {
    const tools = on ? [...a.tools, t.name] : a.tools.filter((x) => x !== t.name);
    saveAgent.mutate(
      { id: a.id, tools },
      {
        onSuccess: () => toast(on ? `已为「${a.name}」启用` : `已为「${a.name}」关闭`),
        onError: failed,
      },
    );
  }

  return (
    <li className="flex flex-wrap items-start gap-x-6 gap-y-3 px-5 py-4">
      <Switch label={`启用${t.label}`} checked={t.enabled} onChange={toggle} />
      <div className="min-w-[240px] flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[14px] font-medium">{t.label}</span>
          {t.confirm && <Badge tone="warn">执行前需确认</Badge>}
          {t.identity && <Badge>以{t.identity}身份</Badge>}
        </div>
        <p className="mt-1 text-[13px] text-muted">{t.description}</p>
        <div className="mt-2 flex flex-wrap gap-1.5">
          {t.scopes.map((s) => (
            <span
              key={s.scope}
              className="rounded-md bg-sunken px-1.5 py-0.5 font-mono text-[11.5px] text-muted"
            >
              {s.scope}
            </span>
          ))}
        </div>
        <Note t={t} />
      </div>
      <div className="w-[116px] shrink-0 text-right">
        <div className="text-[15px] font-semibold tabular-nums">{t.calls}</div>
        <div className="text-[11.5px] text-faint">
          近 30 天调用{t.errors ? ` · ${t.errors} 失败` : ""}
        </div>
      </div>
      <div className="flex w-[200px] shrink-0 flex-col gap-2">
        {agents.map((a) => (
          <label key={a.id} className="flex items-center justify-between gap-3 text-[13px]">
            <span className="truncate text-muted">{a.name}</span>
            <Switch
              label={`在「${a.name}」中启用${t.label}`}
              checked={a.tools.includes(t.name)}
              disabled={!t.enabled}
              onChange={(v) => toggleFor(a, v)}
            />
          </label>
        ))}
      </div>
    </li>
  );
}

function Note({ t }: { t: FeishuToolUse }) {
  const save = useSaveFeishuTool();
  const [draft, setDraft] = useState<string | null>(null);

  if (draft === null)
    return (
      <button
        type="button"
        onClick={() => setDraft(t.note)}
        className="mt-2.5 block text-left text-[13px] text-accent hover:underline"
      >
        {t.note ? `补充说明：${t.note}` : "添加补充说明"}
      </button>
    );
  return (
    <div className="mt-3 space-y-2.5">
      <Field label="补充说明" hint="接在工具说明后面给模型看，写公司自己的用法">
        <Textarea
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          rows={2}
          maxLength={1000}
          placeholder="比如：找制度时优先看「行政」知识库"
        />
      </Field>
      <div className="flex gap-2">
        <Button
          size="sm"
          variant="primary"
          loading={save.isPending}
          onClick={() =>
            save.mutate(
              { name: t.name, enabled: t.enabled, note: draft },
              {
                onSuccess: () => {
                  setDraft(null);
                  toast("已保存");
                },
                onError: failed,
              },
            )
          }
        >
          保存
        </Button>
        <Button size="sm" variant="ghost" onClick={() => setDraft(null)}>
          取消
        </Button>
      </div>
    </div>
  );
}

function Instructions({ detail }: { detail: FeishuDetail }) {
  const save = useSaveFeishuInstructions();
  const [text, setText] = useState(detail.instructions);

  return (
    <Card className="space-y-3 p-5">
      <div>
        <h3 className="text-[15px] font-semibold">使用说明</h3>
        <p className="mt-0.5 text-[13px] text-muted">
          智能体用到飞书工具时，这段话会附在系统提示词后面，告诉模型什么时候用哪个工具。
        </p>
      </div>
      <Textarea
        aria-label="使用说明"
        value={text}
        onChange={(e) => setText(e.target.value)}
        rows={10}
        maxLength={4000}
      />
      <div className="flex gap-2">
        <Button
          variant="primary"
          disabled={text.trim() === detail.instructions}
          loading={save.isPending}
          onClick={() => save.mutate(text, { onSuccess: () => toast("已保存"), onError: failed })}
        >
          保存说明
        </Button>
        <Button
          disabled={text === detail.defaultInstructions}
          onClick={() => setText(detail.defaultInstructions)}
        >
          恢复默认
        </Button>
      </div>
    </Card>
  );
}
