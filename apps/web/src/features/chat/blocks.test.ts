import { describe, expect, it } from "vitest";

import { replyText, toBlocks } from "./blocks";
import { apply, emptyTimeline } from "./timeline";
import type { UiEvent, EventPayload } from "./types";

function ev(id: number, payload: EventPayload, runId: string | null = "r1"): UiEvent {
  return { id, ...payload, runId, at: `2026-12-13T00:00:0${id}Z` };
}

function build(events: UiEvent[]) {
  return toBlocks(events.reduce(apply, emptyTimeline()));
}

describe("blocks.toBlocks", () => {
  it("appends a live empty reply block when run is open with no output yet", () => {
    const blocks = build([
      ev(
        1,
        { type: "user", data: { via: "web", text: "你好", name: "Alice", userId: "u1" } },
        "r1",
      ),
      ev(2, { type: "run_start", data: {} }, "r1"),
    ]);

    expect(blocks).toHaveLength(2);
    expect(blocks[1]).toMatchObject({
      kind: "reply",
      runId: "r1",
      live: true,
      tools: [],
      parts: [],
      startedAt: "2026-12-13T00:00:02Z",
    });
  });

  it("places queued user messages at the bottom with waiting flag while another run is active", () => {
    const blocks = build([
      ev(1, { type: "user", data: { via: "web", text: "q1", name: "Alice", userId: "u1" } }, "r1"),
      ev(2, { type: "run_start", data: {} }, "r1"),
      ev(3, { type: "user", data: { via: "web", text: "q2", name: "Alice", userId: "u1" } }, "r2"),
      ev(4, { type: "text", data: { delta: "处理中" } }, "r1"),
    ]);

    expect(
      blocks.map((b) => (b.kind === "user" ? `u:${b.item.text}:${!!b.waiting}` : "reply")),
    ).toEqual(["u:q1:false", "reply", "u:q2:true"]);
  });

  it("keeps live state and timestamps only on the last segment when a merged message splits a run", () => {
    const blocks = build([
      ev(1, { type: "user", data: { via: "web", text: "q1", name: "Alice", userId: "u1" } }, "r1"),
      ev(2, { type: "run_start", data: {} }, "r1"),
      ev(3, { type: "text", data: { delta: "前半段" } }, "r1"),
      ev(
        4,
        { type: "user", data: { via: "web", text: "补充", name: "Alice", userId: "u1" } },
        "r2",
      ),
      ev(5, { type: "run_merged", data: { into: "r1" } }, "r2"),
      ev(6, { type: "text", data: { delta: "后半段" } }, "r1"),
    ]);

    const replies = blocks.filter((b) => b.kind === "reply");
    expect(replies).toHaveLength(2);
    expect(replies[0]).toMatchObject({
      live: false,
      writing: false,
      startedAt: undefined,
      endedAt: undefined,
    });
    expect(replies[1]).toMatchObject({
      live: true,
      writing: true,
      startedAt: "2026-12-13T00:00:02Z",
    });
  });

  it("attributes a notice-only reply block to the preceding user run", () => {
    const blocks = build([
      ev(1, { type: "user", data: { via: "web", text: "q1", name: "Alice", userId: "u1" } }, "r1"),
      ev(2, { type: "run_start", data: {} }, "r1"),
      ev(3, { type: "run_end", data: { aborted: false, error: "模型超时" } }, "r1"),
    ]);

    expect(blocks[1]).toMatchObject({
      kind: "reply",
      runId: "r1",
      live: false,
      startedAt: "2026-12-13T00:00:02Z",
      endedAt: "2026-12-13T00:00:03Z",
    });
  });
});

describe("blocks.replyText", () => {
  it("joins assistant text parts with blank lines and skips non-text parts", () => {
    const blocks = build([
      ev(1, { type: "user", data: { via: "web", text: "q", name: "Alice", userId: "u1" } }, "r1"),
      ev(2, { type: "text", data: { delta: "第一段" } }, "r1"),
      ev(
        3,
        { type: "confirm", data: { actionId: "a1", title: "确认", body: "b", status: "done" } },
        "r1",
      ),
      ev(4, { type: "text", data: { delta: "第二段" } }, "r1"),
      ev(5, { type: "run_end", data: { aborted: false } }, "r1"),
    ]);

    const reply = blocks[1];
    expect(reply.kind).toBe("reply");
    if (reply.kind === "reply") {
      expect(replyText(reply)).toBe("第一段\n\n第二段");
    }
  });
});
