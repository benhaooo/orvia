import type { ModelEntry, ModelInput, Price } from "./types";

export const tokensText = (n: number | null | undefined, fallback: number) =>
  `${Math.round((n || fallback) / 1000)}K`;

export function priceText(p: Price | null) {
  if (!p) return "未填单价";
  return `输入 $${p.input} · 输出 $${p.output} / 百万 token`;
}

export const modelInput = (m: ModelEntry): ModelInput => ({
  name: m.name,
  model: m.model,
  vision: m.vision,
  contextWindow: m.contextWindow,
  compactLimit: m.compactLimit,
  maxOutput: m.maxOutput,
  price: m.price,
  enabled: m.enabled,
});
