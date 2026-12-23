import { expect, it } from "vitest";

import { blend } from "./blend";

it("数字变到中间值，写法跟着新的文字", () => {
  expect(blend("¥30,000", "¥82,800", 0.5)).toBe("¥56,400");
  expect(blend("38.2%", "40.0%", 0.5)).toBe("39.1%");
  expect(blend("每天 8 小时，共 5 天", "每天 6 小时，共 9 天", 0.5)).toBe("每天 7 小时，共 7 天");
  // 位数变化时，没有千分位的一边也能接上。
  expect(blend("¥900", "¥1,100", 0.5)).toBe("¥1,000");
});

it("不只是数字变了就直接用新的文字", () => {
  expect(blend("12 天", "暂无", 0.5)).toBe("暂无");
  expect(blend("标准版 80 元", "专业版 150 元", 0.5)).toBe("专业版 150 元");
});
