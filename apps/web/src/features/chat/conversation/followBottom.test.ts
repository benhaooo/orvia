import { describe, expect, it } from "vitest";

import { nextStick } from "./followBottom";

const client = 500;

describe("nextStick", () => {
  it("keeps following when content grew again before our scroll-to-bottom event fired", () => {
    // 程序把 scrollTop 从 900 滚到 1500（当时的底部），事件触发前又来了 300px 的回复。
    expect(nextStick(true, 900, { top: 1500, height: 2300, client })).toBe(true);
  });

  it("stops following when the employee scrolls up away from the bottom", () => {
    expect(nextStick(true, 1500, { top: 1200, height: 2000, client })).toBe(false);
  });

  it("does not resume following while scrolling down through history", () => {
    expect(nextStick(false, 600, { top: 900, height: 2000, client })).toBe(false);
  });

  it("resumes following once back near the bottom", () => {
    expect(nextStick(false, 1300, { top: 1450, height: 2000, client })).toBe(true);
  });

  it("stays following when the list shrinks and the browser clamps to the bottom", () => {
    expect(nextStick(true, 1500, { top: 1300, height: 1800, client })).toBe(true);
  });
});
