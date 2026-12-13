import { useState } from "react";

import { Button, Checkbox, Field, Input, Select, Sheet, confirmDialog, toast } from "@/ui";

import { useDeleteService, useSaveModel, useSaveService, useTestService } from "./api";
import { tokensText } from "./format";
import type { Preset, PresetModel, Protocol, ModelService } from "./types";

const PROTOCOLS: { value: Protocol; label: string }[] = [
  { value: "openai", label: "OpenAI 兼容（Chat Completions）" },
  { value: "anthropic", label: "Anthropic（Messages）" },
  { value: "google", label: "Gemini" },
];

/** 新建或编辑模型服务。新建时可以顺便勾选预设里的常见模型。 */
export function ServiceSheet({
  service: s,
  presets,
  open,
  onOpenChange,
}: {
  service?: ModelService;
  presets: Preset[];
  open: boolean;
  onOpenChange: (o: boolean) => void;
}) {
  const first = presets.find((p) => p.provider === (s?.provider ?? "deepseek")) ?? presets[0];
  const [provider, setProvider] = useState(first.provider);
  const [name, setName] = useState(s?.name ?? first.name);
  const [baseUrl, setBaseUrl] = useState(s?.baseUrl ?? first.baseUrl);
  const [api, setApi] = useState<Protocol>(s?.api ?? first.api);
  const [apiKey, setApiKey] = useState("");
  const [removeKey, setRemoveKey] = useState(false);
  const [picked, setPicked] = useState<string[]>(s ? [] : (first.models ?? []).map((m) => m.model));
  const [testModel, setTestModel] = useState(s?.models[0]?.model ?? first.models?.[0]?.model ?? "");
  const save = useSaveService();
  const saveModel = useSaveModel();
  const remove = useDeleteService();
  const test = useTestService();

  const preset = presets.find((p) => p.provider === provider) ?? first;
  // 密钥只属于原地址：地址改了必须重新填写，服务端也会拒绝。
  const needsKey =
    !!s?.hasKey && baseUrl.trim().replace(/\/+$/, "") !== s.baseUrl && !apiKey.trim() && !removeKey;

  function pickPreset(p: string) {
    const next = presets.find((x) => x.provider === p);
    if (!next) return;
    if (!s && (name === preset.name || !name.trim())) setName(next.name);
    setProvider(next.provider);
    setBaseUrl(next.baseUrl);
    setApi(next.api);
    if (!s) setPicked((next.models ?? []).map((m) => m.model));
    setTestModel(next.models?.[0]?.model ?? testModel);
  }

  async function submit() {
    try {
      const { id } = await save.mutateAsync({
        id: s?.id,
        name: name.trim(),
        provider,
        api,
        baseUrl: baseUrl.trim(),
        apiKey: apiKey.trim(),
        removeKey,
      });
      // 逐个保存：租户还没有默认模型时，第一个保存的模型成为默认模型。
      for (const model of (preset.models ?? []).filter((x) => picked.includes(x.model))) {
        // oxlint-disable-next-line no-await-in-loop -- 顺序决定默认模型。
        await saveModel.mutateAsync({ serviceId: id, ...fromPreset(model) });
      }
      toast(s ? "已保存" : "已添加");
      onOpenChange(false);
    } catch (e) {
      toast((e as Error).message, "error");
    }
  }

  function runTest() {
    test.mutate(
      {
        serviceId: s?.id,
        provider,
        api,
        baseUrl: baseUrl.trim(),
        apiKey: apiKey.trim(),
        model: testModel.trim(),
      },
      { onError: (e) => toast(e.message, "error") },
    );
  }

  async function del() {
    if (!s) return;
    const ok = await confirmDialog({
      title: `删除「${s.name}」？`,
      body: "这个服务下的模型会一起删除，不能恢复。",
      confirmLabel: "删除",
      danger: true,
    });
    if (!ok) return;
    remove.mutate(s.id, {
      onSuccess: () => {
        toast("已删除");
        onOpenChange(false);
      },
      onError: (e) => toast(e.message, "error"),
    });
  }

  const busy = save.isPending || saveModel.isPending;
  return (
    <Sheet
      open={open}
      onOpenChange={onOpenChange}
      title={s ? "编辑模型服务" : "添加模型服务"}
      description="一个接口地址加一份密钥。密钥加密保存，只发给这个地址。"
      footer={
        <>
          {s && (
            <Button
              variant="danger"
              className="mr-auto"
              loading={remove.isPending}
              onClick={() => void del()}
            >
              删除
            </Button>
          )}
          <Button onClick={() => onOpenChange(false)}>取消</Button>
          <Button
            variant="primary"
            loading={busy}
            disabled={!name.trim() || !baseUrl.trim() || needsKey}
            onClick={() => void submit()}
          >
            {s ? "保存" : "添加"}
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        <Field label="服务商">
          <Select
            value={provider}
            onChange={pickPreset}
            options={presets.map((p) => ({ value: p.provider, label: p.name }))}
            className="w-full"
            aria-label="服务商"
          />
        </Field>
        <Field label="名称" hint="在后台和智能体编辑页显示">
          <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={40} />
        </Field>
        <Field label="接口地址">
          <Input
            value={baseUrl}
            onChange={(e) => setBaseUrl(e.target.value)}
            placeholder="https://"
            className="font-mono"
            spellCheck={false}
          />
        </Field>
        <Field label="接口协议">
          <Select
            value={api}
            onChange={setApi}
            options={PROTOCOLS}
            className="w-full"
            aria-label="接口协议"
          />
        </Field>
        <Field
          label="密钥"
          hint={
            needsKey
              ? "改了接口地址，需要重新填写密钥"
              : s?.hasKey
                ? "已保存（加密存储），留空表示不修改"
                : "加密后保存。服务不需要密钥时留空"
          }
        >
          <Input
            type="password"
            value={apiKey}
            onChange={(e) => setApiKey(e.target.value)}
            placeholder={s?.hasKey && !removeKey ? "••••••••••••" : ""}
            className="font-mono"
            autoComplete="off"
          />
        </Field>
        {s?.hasKey && (
          <label className="flex cursor-pointer items-center gap-2.5 text-[13px] text-muted">
            <Checkbox checked={removeKey} onChange={setRemoveKey} />
            删除已保存的密钥（这个服务不需要密钥）
          </label>
        )}

        <div className="space-y-2 border-t border-line pt-5">
          <span className="block text-[13px] font-medium">测试连接</span>
          <div className="flex gap-2">
            <Input
              value={testModel}
              onChange={(e) => setTestModel(e.target.value)}
              placeholder="用哪个模型名测试"
              className="font-mono"
              spellCheck={false}
            />
            <Button
              loading={test.isPending}
              disabled={!baseUrl.trim() || !testModel.trim() || needsKey}
              onClick={runTest}
            >
              测试
            </Button>
          </div>
          {test.data && (
            <p className={test.data.ok ? "text-[13px] text-ok" : "text-[13px] text-bad"}>
              {test.data.ok
                ? `连接正常，用时 ${(test.data.ms / 1000).toFixed(1)} 秒`
                : `连接失败：${test.data.message}`}
            </p>
          )}
        </div>

        {!s && (preset.models?.length ?? 0) > 0 && (
          <div className="space-y-2 border-t border-line pt-5">
            <span className="block text-[13px] font-medium">同时添加这些模型</span>
            {preset.models!.map((m) => (
              <label
                key={m.model}
                className="flex cursor-pointer items-center gap-2.5 text-[13.5px]"
              >
                <Checkbox
                  checked={picked.includes(m.model)}
                  onChange={(v) =>
                    setPicked(v ? [...picked, m.model] : picked.filter((x) => x !== m.model))
                  }
                />
                {m.name}
                <span className="text-[12px] text-faint">
                  {m.model} · 上下文 {tokensText(m.contextWindow, 128_000)}
                  {m.vision ? " · 能看图" : ""}
                </span>
              </label>
            ))}
          </div>
        )}
      </div>
    </Sheet>
  );
}

const fromPreset = (m: PresetModel) => ({
  name: m.name,
  model: m.model,
  vision: m.vision,
  contextWindow: m.contextWindow ?? null,
  compactLimit: null,
  maxOutput: null,
  price: m.price ?? null,
});
