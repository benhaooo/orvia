import { describe, expect, it } from "vitest";

import { nextShown } from "./steadyText";

/** 从 shown 开始，每一步放出多少个字，直到放完。 */
function steps(text: string, shown: number, writing: boolean) {
  const out: number[] = [];
  while (shown < text.length) {
    const next = nextShown(text, shown, writing);
    out.push(next - shown);
    shown = next;
  }
  return out;
}

describe("nextShown", () => {
  it("积压越多放得越快", () => {
    expect(nextShown("字".repeat(100), 0, true)).toBe(20);
    expect(nextShown("字".repeat(10), 0, true)).toBe(2);
  });

  it("至少放出一个字，能放完，不超出", () => {
    for (const writing of [true, false]) {
      const s = steps("字".repeat(150), 0, writing);
      expect(Math.min(...s)).toBe(1);
      expect(s.reduce((a, b) => a + b)).toBe(150);
    }
  });

  it("写完后很快放完", () => {
    // 40 毫秒一步，8 步约 0.3 秒。
    expect(steps("字".repeat(150), 0, false).length).toBeLessThanOrEqual(8);
  });

  it("不切开表情", () => {
    expect(nextShown("😀😀", 0, true)).toBe(2);
  });
});
