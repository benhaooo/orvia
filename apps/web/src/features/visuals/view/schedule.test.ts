import { describe, expect, it } from "vitest";

import { scheduleModel } from "./schedule";

const axis = (tasks: object[]) => {
  const model = scheduleModel({ start: 1, end: 11, tasks });
  return [model?.start, model?.end, model?.fixed];
};

describe("甘特图", () => {
  it("起止都算在内，写反了也能认", () => {
    const model = scheduleModel({
      tasks: [
        { name: "需求", start: 1, end: 2 },
        { name: "上线", start: 11 },
        { name: "测试", start: 10, end: 8 },
      ],
    });
    expect(model).toMatchObject({ start: 1, end: 12 });
    expect(model?.tasks.map((t) => [t.from, t.to, t.range])).toEqual([
      [1, 3, "第 1–2 周"],
      [11, 12, "第 11 周"],
      [8, 11, "第 8–10 周"],
    ]);
  });

  it("标签上写了起止时间时，时间轴不随任务变化", () => {
    const design = { name: "设计", start: 2, end: 4 };
    expect(axis([design])).toEqual([1, 12, true]);
    expect(axis([design, { name: "上线", start: 11 }])).toEqual([1, 12, true]);
    expect(scheduleModel({ tasks: [design] })?.fixed).toBe(false);
  });

  it("支持日期，跨月也按天算", () => {
    const model = scheduleModel({
      tasks: [
        { name: "设计", start: "2026-01-28", end: "2026-02-03" },
        { name: "开发", start: "2026/2/4", end: "2026/3/31" },
        { name: "没有时间" },
      ],
    });
    expect(model?.tasks.map((t) => [t.to - t.from, t.range])).toEqual([
      [7, "1/28–2/3"],
      [56, "2/4–3/31"],
    ]);
    expect(model?.ticks.length).toBeLessThanOrEqual(12);
    expect(scheduleModel({ tasks: [] })).toBeNull();
  });
});
