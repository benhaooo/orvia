import { expect, it } from "vitest";

import { lineCount } from "./measure";

it("估算文字折成几行", () => {
  expect(lineCount("改好后重新提交", 12, Infinity)).toBe(1);
  expect(lineCount("改好后重新提交", 12, 84)).toBe(1);
  expect(lineCount("改好后重新提交", 12, 72)).toBe(2);
  expect(lineCount("回到 beforeSleep 下一轮", 12, 72)).toBe(3);
  expect(lineCount("supercalifragilistic", 12, 60)).toBe(2);
  expect(lineCount("", 12, 60)).toBe(1);
});
