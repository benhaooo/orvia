import { describe, expect, it } from "vitest";

import { chartModel, compact, slices, ticks } from "./model";

describe("图表数据", () => {
  it("读取系列、名称列和数值格式", () => {
    const m = chartModel({
      type: "line",
      x: "month",
      series: [{ key: "cost", label: "费用", prefix: "¥" }],
      data: [
        { month: "1 月", cost: 1200 },
        { month: "2 月", cost: "暂无" },
      ],
    });
    expect(m?.rows).toEqual([
      { name: "1 月", values: [1200] },
      { name: "2 月", values: [null] },
    ]);
    expect(m?.series[0].format(-1200.5)).toBe("-¥1,200.5");
  });

  it("没写 series 时画出全部数字列", () => {
    const m = chartModel({ data: [{ name: "甲", a: 1, note: "x", b: 2 }] });
    expect(m?.series.map((s) => s.key)).toEqual(["a", "b"]);
  });

  it.each([[{}], [{ data: "x" }], [{ data: [1, null] }], [{ data: [{ name: "甲" }] }]])(
    "画不了的数据返回 null：%j",
    (props) => expect(chartModel(props)).toBe(null),
  );

  it("标签还没写完时只有系列，写完了还没有数据才算画不了", () => {
    const head = { type: "line", series: [{ key: "v", label: "收入" }] };
    expect(chartModel({ ...head, data: [{ name: "甲", v: 1 }], unfinished: true })).toMatchObject({
      series: [{ label: "收入" }],
      rows: [],
    });
    expect(chartModel(head)).toBe(null);
  });

  it("刻度是整齐的数字并覆盖全部数据", () => {
    expect(ticks([0, 87])).toEqual([0, 25, 50, 75, 100]);
    expect(ticks([-30, 50])).toEqual([-40, -20, 0, 20, 40, 60]);
    expect(ticks([0.3, null])).toEqual([0, 0.1, 0.2, 0.3]);
    // 全是 0 时上下界也不能重合，否则算坐标会除以 0。
    expect(ticks([0]).length).toBeGreaterThan(1);
  });

  it("大数用万、亿缩写", () => {
    expect([950, 12_000, 350_000_000].map(compact)).toEqual(["950", "1.2万", "3.5亿"]);
  });

  it("饼图把最小的几块并成其他", () => {
    const data = Array.from({ length: 10 }, (_, i) => ({ name: `${i}`, v: i + 1 }));
    const out = slices(chartModel({ type: "pie", series: ["v"], data })!);
    expect(out).toHaveLength(8);
    expect(out.at(-1)).toMatchObject({ name: "其他", value: 1 + 2 + 3 });
    expect(out.reduce((sum, s) => sum + s.share, 0)).toBeCloseTo(1);
  });
});
