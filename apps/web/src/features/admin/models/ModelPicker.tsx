import { linkClick } from "@/app/router";
import { Select } from "@/ui";

import { useModels } from "./api";
import { tokensText } from "./format";
import type { ModelEntry } from "./types";

const DEFAULT = "default";

/** 智能体编辑页的模型选择：只能选已启用的模型；value 为 null 表示使用默认模型。 */
export function ModelPicker({
  value,
  onChange,
}: {
  value: string | null;
  onChange: (id: string | null) => void;
}) {
  const { data } = useModels();
  const all = (data?.services ?? []).flatMap((s) => s.models.map((m) => ({ m, service: s })));
  const def = all.find((x) => x.m.isDefault)?.m;
  const usable = all.filter((x) => x.m.enabled && x.service.enabled);
  const current = all.find((x) => x.m.id === value)?.m;
  const shown = value ? current : def;

  const options = [
    { value: DEFAULT, label: def ? `默认（${def.name}）` : "默认（还没有设置）" },
    ...usable.map(({ m, service }) => ({ value: m.id, label: m.name, hint: service.name })),
  ];
  // 已选的模型被停用时仍要显示出来，管理员才知道要换一个。
  if (current && !usable.some((x) => x.m.id === current.id))
    options.push({ value: current.id, label: `${current.name}（已停用）`, hint: "" });

  return (
    <div className="space-y-2">
      <Select
        value={value ?? DEFAULT}
        onChange={(v) => onChange(v === DEFAULT ? null : v)}
        options={options}
        className="w-full sm:w-96"
        aria-label="模型"
      />
      <p className="text-xs text-faint">
        {shown ? summary(shown) : "还没有模型。"} 模型和密钥在
        <a
          href="/admin/models"
          onClick={linkClick("/admin/models")}
          className="mx-0.5 text-accent hover:underline"
        >
          「模型」
        </a>
        页管理。
      </p>
    </div>
  );
}

const summary = (m: ModelEntry) =>
  `${m.model}${m.vision ? " · 能看图" : " · 不能看图"} · 上下文 ${tokensText(m.contextWindow, 128_000)} · 整理上限 ${tokensText(m.compactLimit, 200_000)}。`;
