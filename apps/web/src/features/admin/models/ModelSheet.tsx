import { useState } from "react";

import { Button, Checkbox, Field, Input, Select, Sheet, toast } from "@/ui";

import { useSaveModel } from "./api";
import type { ModelEntry, ModelInput, ModelService, Preset, Price } from "./types";

const EMPTY_PRICE: Price = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 };

/** 新建或编辑一个模型。启停和删除在列表上操作。 */
export function ModelSheet({
  service,
  model: m,
  presets,
  open,
  onOpenChange,
}: {
  service: ModelService;
  model?: ModelEntry;
  presets: Preset[];
  open: boolean;
  onOpenChange: (o: boolean) => void;
}) {
  const [v, setV] = useState<ModelInput>(
    m
      ? {
          name: m.name,
          model: m.model,
          vision: m.vision,
          contextWindow: m.contextWindow,
          compactLimit: m.compactLimit,
          maxOutput: m.maxOutput,
          price: m.price,
        }
      : {
          name: "",
          model: "",
          vision: false,
          contextWindow: null,
          compactLimit: null,
          maxOutput: null,
          price: null,
        },
  );
  const save = useSaveModel();
  const set = (patch: Partial<ModelInput>) => setV({ ...v, ...patch });
  const added = new Set(service.models.map((x) => x.model));
  const known = (presets.find((p) => p.provider === service.provider)?.models ?? []).filter(
    (x) => !added.has(x.model),
  );

  function submit() {
    save.mutate(
      { ...v, id: m?.id, serviceId: service.id, enabled: m?.enabled },
      {
        onSuccess: () => {
          toast(m ? "已保存" : "已添加");
          onOpenChange(false);
        },
        onError: (e) => toast(e.message, "error"),
      },
    );
  }

  return (
    <Sheet
      open={open}
      onOpenChange={onOpenChange}
      title={m ? "编辑模型" : "添加模型"}
      description={`属于「${service.name}」`}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>取消</Button>
          <Button
            variant="primary"
            loading={save.isPending}
            disabled={!v.model.trim()}
            onClick={submit}
          >
            {m ? "保存" : "添加"}
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        {!m && known.length > 0 && (
          <Field label="常见模型" hint="选一个预填下面的参数">
            <Select
              value={undefined}
              placeholder="选择"
              className="w-full"
              aria-label="常见模型"
              options={known.map((x) => ({ value: x.model, label: x.name }))}
              onChange={(id) => {
                const x = known.find((k) => k.model === id)!;
                set({
                  name: x.name,
                  model: x.model,
                  vision: x.vision,
                  contextWindow: x.contextWindow ?? null,
                  price: x.price ?? null,
                });
              }}
            />
          </Field>
        )}
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="模型名" hint="发给服务商的名字">
            <Input
              value={v.model}
              onChange={(e) => set({ model: e.target.value })}
              placeholder="如 deepseek-v4-pro"
              className="font-mono"
              spellCheck={false}
            />
          </Field>
          <Field label="显示名" hint="留空用模型名">
            <Input value={v.name} onChange={(e) => set({ name: e.target.value })} maxLength={60} />
          </Field>
          <NumberField
            label="上下文窗口"
            hint="单位 token，留空按 128000"
            value={v.contextWindow}
            onChange={(n) => set({ contextWindow: n })}
          />
          <NumberField
            label="整理上限"
            hint="对话长到这里就整理成摘要，留空按 200000"
            value={v.compactLimit}
            onChange={(n) => set({ compactLimit: n })}
          />
          <NumberField
            label="最长回答"
            hint="单次回答的 token 上限，留空按 8192"
            value={v.maxOutput}
            onChange={(n) => set({ maxOutput: n })}
          />
        </div>
        <label className="flex cursor-pointer items-start gap-2.5">
          <Checkbox checked={v.vision} onChange={(vision) => set({ vision })} className="mt-0.5" />
          <span className="text-sm">
            能看图
            <span className="block text-xs text-faint">
              模型支持图片输入时打开：它能查看图片，并把做好的 PPT、文档渲染成图片自己检查
            </span>
          </span>
        </label>

        <div className="space-y-3 border-t border-line pt-5">
          <label className="flex cursor-pointer items-center gap-2.5 text-[13.5px]">
            <Checkbox
              checked={!!v.price}
              onChange={(on) => set({ price: on ? (v.price ?? EMPTY_PRICE) : null })}
            />
            填写单价（美元 / 百万 token），用于概览页的费用统计
          </label>
          {v.price && (
            <div key={v.model} className="grid gap-4 sm:grid-cols-2">
              <PriceField
                label="输入"
                value={v.price.input}
                onChange={(n) => set({ price: { ...v.price!, input: n } })}
              />
              <PriceField
                label="输出"
                value={v.price.output}
                onChange={(n) => set({ price: { ...v.price!, output: n } })}
              />
              <PriceField
                label="缓存命中"
                value={v.price.cacheRead}
                onChange={(n) => set({ price: { ...v.price!, cacheRead: n } })}
              />
              <PriceField
                label="缓存写入"
                value={v.price.cacheWrite}
                onChange={(n) => set({ price: { ...v.price!, cacheWrite: n } })}
              />
            </div>
          )}
        </div>
      </div>
    </Sheet>
  );
}

function NumberField({
  label,
  hint,
  value,
  onChange,
}: {
  label: string;
  hint: string;
  value: number | null;
  onChange: (n: number | null) => void;
}) {
  return (
    <Field label={label} hint={hint}>
      <Input
        inputMode="numeric"
        value={value ?? ""}
        onChange={(e) => {
          const n = parseInt(e.target.value.replace(/\D/g, ""), 10);
          onChange(Number.isFinite(n) && n > 0 ? n : null);
        }}
        className="font-mono"
      />
    </Field>
  );
}

function PriceField({
  label,
  value,
  onChange,
}: {
  label: string;
  value: number;
  onChange: (n: number) => void;
}) {
  const [text, setText] = useState(String(value));
  return (
    <Field label={label}>
      <Input
        inputMode="decimal"
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          const n = parseFloat(e.target.value);
          onChange(Number.isFinite(n) && n >= 0 ? n : 0);
        }}
        className="font-mono"
      />
    </Field>
  );
}
