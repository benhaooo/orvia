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
      steps: [],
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

const user = (id: number) =>
  ev(id, { type: "user", data: { via: "web", text: "q", name: "Alice", userId: "u1" } }, "r1");
const tool = (id: number, tid: string): UiEvent[] => [
  ev(id, { type: "tool_start", data: { id: tid, name: "bash", label: "执行命令", args: null } }),
  ev(id + 1, { type: "tool_end", data: { id: tid, name: "bash", ok: true, output: "", ms: 5 } }),
];
const text = (id: number, delta: string) => ev(id, { type: "text", data: { delta } });
const kinds = (b: ReturnType<typeof build>[number]) =>
  b.kind === "reply"
    ? {
        steps: b.steps.map((s) => (s.kind === "tool" ? `tool:${s.id}` : `note:${s.text}`)),
        answer: replyText(b, (id) => `[图 ${id}]`),
      }
    : null;

describe("blocks reply process", () => {
  it("keeps narration between tool calls in the process, in order, and only the tail as the answer", () => {
    const blocks = build([
      user(1),
      ev(2, { type: "run_start", data: {} }),
      text(3, "我先查一下"),
      ...tool(4, "t1"),
      text(6, "接下来修正脚本"),
      ...tool(7, "t2"),
      text(9, "## 已完成"),
      ev(10, { type: "run_end", data: { aborted: false } }),
    ]);
    expect(kinds(blocks[1])).toEqual({
      steps: ["note:我先查一下", "tool:t1", "note:接下来修正脚本", "tool:t2"],
      answer: "## 已完成",
    });
  });

  it("moves streamed text into the process once a tool call follows it", () => {
    const events = [user(1), ev(2, { type: "run_start", data: {} }), text(3, "我先查一下")];
    expect(kinds(build(events)[1])).toEqual({ steps: [], answer: "我先查一下" });
    expect(kinds(build([...events, ...tool(4, "t1")])[1])).toEqual({
      steps: ["note:我先查一下", "tool:t1"],
      answer: "",
    });
  });

  it("keeps a reply with an interactive UI out of the process", () => {
    const ui = "试算如下\n```ui\n<box/>\n```";
    const blocks = build([user(1), text(2, ui), ...tool(3, "t1"), text(5, "好了")]);
    const reply = blocks[1];
    expect(kinds(reply)).toEqual({ steps: ["tool:t1"], answer: "试算如下\n\n[图 r1:0]\n\n好了" });
    expect(reply.kind === "reply" && reply.parts).toMatchObject([{ text: ui }, { text: "好了" }]);
  });

  it("numbers interactive UIs across the segments of one run", () => {
    const ui = "```ui\n<box/>\n```";
    const blocks = build([
      user(1),
      ev(2, { type: "run_start", data: {} }),
      text(3, `${ui}\n${ui}`),
      ev(4, { type: "user", data: { via: "web", text: "补充", name: "A", userId: "u1" } }, "r2"),
      ev(5, { type: "run_merged", data: { into: "r1" } }, "r2"),
      text(6, ui),
    ]);
    expect(blocks.flatMap((b) => (b.kind === "reply" ? [b.visualStart] : []))).toEqual([0, 2]);
  });

  it("keeps confirm cards out of the process", () => {
    const blocks = build([
      user(1),
      text(2, "需要你确认"),
      ev(3, {
        type: "confirm",
        data: { actionId: "a1", title: "发消息", body: "b", status: "pending" },
      }),
      ...tool(4, "t1"),
    ]);
    const reply = blocks[1];
    expect(reply.kind === "reply" && reply.parts.map((p) => p.kind)).toEqual(["confirm"]);
    expect(kinds(reply)?.steps).toEqual(["note:需要你确认", "tool:t1"]);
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
      expect(replyText(reply, () => "")).toBe("第一段\n\n第二段");
    }
  });
});
