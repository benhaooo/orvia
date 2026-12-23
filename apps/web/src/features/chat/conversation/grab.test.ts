import { describe, expect, it } from "vitest";

import { stretch } from "./grab";

describe("stretch", () => {
  it("离得越远跟得越少，且到不了上限", () => {
    const near = stretch(10, 0).x;
    const far = stretch(1000, 0).x;
    expect(near).toBeGreaterThan(8);
    expect(far).toBeGreaterThan(near);
    expect(far).toBeLessThan(80);
  });

  it("往上只能动一点，往下不受这个限制", () => {
    expect(stretch(0, -500).y).toBe(-8);
    expect(stretch(0, 500).y).toBeGreaterThan(60);
  });
});
