import { useState } from "react";

import { Button, Card, Field, Input, Segmented, Select, toast } from "@/ui";
import { Check, X } from "@/ui/icons";

import { useSaveFeishu, useTestFeishu } from "../api";
import type { Edition, FeishuDetail } from "./types";

export function ConfigForm({ detail }: { detail: FeishuDetail }) {
  const c = detail.config;
  const [edition, setEdition] = useState<Edition>(c?.edition ?? "feishu");
  const [appId, setAppId] = useState(c?.appId ?? "");
  const [secret, setSecret] = useState("");
  const [agentId, setAgentId] = useState(c?.agentId ?? detail.agents[0]?.id);
  const saveFeishu = useSaveFeishu();
  const testFeishu = useTestFeishu();
  const creds = {
    appId: appId.trim(),
    ...(secret.trim() ? { appSecret: secret.trim() } : {}),
    edition,
  };
  // 测试结果只对测试时的那组凭证有效，改了凭证就不再显示。
  const credsKey = JSON.stringify(creds);
  const [tested, setTested] = useState<{ key: string; ok: boolean; text: string } | null>(null);
  const result = tested?.key === credsKey ? tested : null;

  function test() {
    testFeishu.mutate(creds, {
      onSuccess: (r) =>
        setTested(
          r.ok
            ? { key: credsKey, ok: true, text: `凭证有效，机器人「${r.bot!.name}」` }
            : { key: credsKey, ok: false, text: r.error ?? "没有通过" },
        ),
      onError: (e) => setTested({ key: credsKey, ok: false, text: e.message }),
    });
  }

  function save() {
    saveFeishu.mutate(
      { ...creds, agentId },
      {
        onSuccess: () => {
          setSecret("");
          toast(c ? "已保存，正在应用新配置" : "飞书已接入");
        },
        onError: (e) => toast(e.message, "error"),
      },
    );
  }

  return (
    <div className="grid gap-5 lg:grid-cols-[1fr_340px]">
      <Card className="space-y-5 p-5">
        <div className="text-[15px] font-semibold">应用凭证</div>
        <Field label="版本">
          <Segmented
            value={edition}
            onChange={setEdition}
            options={[
              { value: "feishu", label: "飞书" },
              { value: "lark", label: "Lark 国际版" },
            ]}
          />
        </Field>
        <Field label="App ID" hint="开放平台 → 凭证与基础信息">
          <Input
            value={appId}
            onChange={(e) => setAppId(e.target.value)}
            placeholder="cli_xxxxxxxxxxxxxxxx"
            className="font-mono"
            spellCheck={false}
          />
        </Field>
        <Field
          label="App Secret"
          hint={c?.hasSecret ? "已保存（加密存储）。留空表示不修改" : "加密后保存在数据库里"}
        >
          <Input
            type="password"
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
            placeholder={c?.hasSecret ? "••••••••••••" : "粘贴 App Secret"}
            className="font-mono"
            autoComplete="off"
          />
        </Field>
        {c && appId.trim() && appId.trim() !== c.appId && (
          <p className="rounded-xl bg-warn/10 px-3.5 py-2.5 text-[13px] text-warn">
            换成另一个应用后，员工需要重新授权，飞书里的旧会话不会迁移。
          </p>
        )}
        <div className="flex flex-wrap items-center gap-3 border-t border-line pt-4">
          <Button onClick={test} loading={testFeishu.isPending} disabled={!appId.trim()}>
            测试连接
          </Button>
          {result && (
            <span
              className={`flex items-center gap-1.5 text-[13px] ${result.ok ? "text-ok" : "text-bad"}`}
            >
              {result.ok ? <Check className="h-4 w-4" /> : <X className="h-4 w-4" />}
              {result.text}
            </span>
          )}
        </div>
      </Card>

      <div className="space-y-5">
        <Card className="space-y-3 p-5">
          <div className="text-[15px] font-semibold">机器人</div>
          <Field label="使用的智能体" hint="员工在飞书里和机器人对话时，由它来回答">
            <Select
              value={agentId}
              onChange={setAgentId}
              options={detail.agents.map((a) => ({ value: a.id, label: a.name }))}
              className="w-full"
              aria-label="使用的智能体"
            />
          </Field>
        </Card>
        <Card className="p-5">
          <div className="text-[15px] font-semibold">员工授权范围</div>
          <p className="mt-1 mb-3 text-[12.5px] leading-relaxed text-muted">
            跟着开着的飞书工具自动决定，在「连接器 →
            飞书」里开关工具。开放平台「用户身份权限」要开通下面这些。
          </p>
          <ul className="space-y-2">
            {detail.setup.userScopes.map((s) => (
              <li key={s.scope} className="min-w-0">
                <span className="block font-mono text-[12px]">{s.scope}</span>
                <span className="block text-[12.5px] text-muted">{s.label}</span>
              </li>
            ))}
          </ul>
        </Card>
        <Button
          variant="primary"
          className="w-full"
          loading={saveFeishu.isPending}
          disabled={!appId.trim() || (!c && !secret.trim())}
          onClick={save}
        >
          {c ? "保存配置" : "接入飞书"}
        </Button>
      </div>
    </div>
  );
}
