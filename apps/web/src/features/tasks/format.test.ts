import { describe, expect, it } from "vitest";

import { resultText, runNote } from "./format";

describe("resultText", () => {
  it("says where the result goes", () => {
    expect(resultText({ deliverTo: "web", chatName: null })).toBe("只留在网页");
    expect(resultText({ deliverTo: "feishu_dm", chatName: null })).toBe("发到飞书私聊");
    expect(resultText({ deliverTo: "feishu_group", chatName: "周报群" })).toBe(
      "发到飞书群「周报群」",
    );
  });
});

describe("runNote", () => {
  const at = "2026-12-26T01:00:00Z";
  it("stays quiet when there is nothing to tell", () => {
    expect(runNote(null)).toBeNull();
    expect(runNote({ status: "succeeded", at, deliveryError: null })).toBeNull();
  });
  it("tells a failed run from an undelivered result", () => {
    expect(runNote({ status: "running", at, deliveryError: null })?.label).toBe("正在执行");
    expect(runNote({ status: "failed", at, deliveryError: null })?.label).toBe("失败");
    expect(runNote({ status: "aborted", at, deliveryError: null })?.label).toBe("已停止");
    expect(runNote({ status: "succeeded", at, deliveryError: "没有关联飞书" })).toEqual({
      tone: "warn",
      label: "没送达",
      detail: "没有关联飞书",
    });
  });
});
