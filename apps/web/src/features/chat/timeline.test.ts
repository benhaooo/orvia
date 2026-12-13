import { describe, expect, it } from "vitest";

import { apply, emptyTimeline, myOpenRuns, type Timeline } from "./timeline";
import type { UiEvent } from "./types";

function ev(
  id: number,
  type: string,
  data: Record<string, unknown> = {},
  runId: string | null = "r1",
): UiEvent {
  return { id, type, runId, data, at: `2026-12-13T00:00:0${id}Z` };
}

function feed(events: UiEvent[]): Timeline {
  return events.reduce(apply, emptyTimeline());
}

describe("timeline.apply", () => {
  it("ignores duplicate or out-of-order events by id", () => {
    const t = feed([
      ev(2, "text", { delta: "hello" }),
      ev(2, "text", { delta: " dup" }),
      ev(1, "text", { delta: " old" }),
    ]);

    expect(t.lastId).toBe(2);
    expect(t.items).toHaveLength(1);
    expect(t.items[0]).toMatchObject({ kind: "assistant", text: "hello" });
  });

  it("merges consecutive text deltas within the same run and splits across runs", () => {
    const t = feed([
      ev(1, "text", { delta: "foo" }, "r1"),
      ev(2, "text", { delta: "bar" }, "r1"),
      ev(3, "text", { delta: "baz" }, "r2"),
    ]);

    expect(t.items).toEqual([
      { kind: "assistant", key: "e1", runId: "r1", text: "foobar" },
      { kind: "assistant", key: "e3", runId: "r2", text: "baz" },
    ]);
  });

  it("updates tool call and confirmation cards in place", () => {
    const t = feed([
      ev(1, "tool_start", { id: "t1", name: "bash", label: "执行命令", args: { cmd: "ls" } }),
      ev(2, "tool_end", { id: "t1", ok: true, output: "ok", ms: 42 }),
      ev(3, "confirm", { actionId: "a1", title: "发消息", body: "hi", status: "pending" }),
      ev(4, "confirm", {
        actionId: "a1",
        title: "发消息",
        body: "hi",
        status: "done",
        detail: "已发送",
      }),
    ]);

    expect(t.items).toHaveLength(2);
    expect(t.items[0]).toMatchObject({
      kind: "tool",
      id: "t1",
      done: true,
      ok: true,
      output: "ok",
      ms: 42,
    });
    expect(t.items[1]).toEqual({
      kind: "confirm",
      key: "e3",
      actionId: "a1",
      title: "发消息",
      body: "hi",
      status: "done",
      detail: "已发送",
    });
  });

  it("reorders queued user message when its run starts", () => {
    const t = feed([
      ev(1, "user", { text: "q1", name: "Alice", userId: "u1" }, "r1"),
      ev(2, "run_start", {}, "r1"),
      ev(3, "user", { text: "q2", name: "Alice", userId: "u1" }, "r2"),
      ev(4, "text", { delta: "ans1" }, "r1"),
      ev(5, "run_end", {}, "r1"),
      ev(6, "run_start", {}, "r2"),
    ]);

    expect(t.items.map((x) => `${x.kind}:${"runId" in x ? x.runId : ""}`)).toEqual([
      "user:r1",
      "assistant:r1",
      "user:r2",
    ]);
    expect(t.open).toEqual(["r2"]);
  });

  it("moves merged user message to adoption point and closes its open entry", () => {
    const t = feed([
      ev(1, "user", { text: "q1", name: "Alice", userId: "u1" }, "r1"),
      ev(2, "run_start", {}, "r1"),
      ev(3, "user", { text: "补充一句", name: "Alice", userId: "u1" }, "r2"),
      ev(4, "text", { delta: "第一段" }, "r1"),
      ev(5, "run_merged", {}, "r2"),
    ]);

    expect(t.open).toEqual(["r1"]);
    expect(t.items.map((x) => `${x.kind}:${"runId" in x ? x.runId : ""}`)).toEqual([
      "user:r1",
      "assistant:r1",
      "user:r2",
    ]);
  });

  it("aborts unfinished tools, clears live outputs, and appends notice on run_end", () => {
    const t = feed([
      ev(1, "user", { text: "run", name: "Alice", userId: "u1" }, "r1"),
      ev(2, "tool_start", { id: "t1", name: "bash", label: "命令", args: {} }, "r1"),
      ev(
        3,
        "outputs",
        { files: [{ path: "a.txt", name: "a.txt", size: 1, modified: "now" }] },
        "r1",
      ),
      ev(4, "run_end", { aborted: true }, "r1"),
    ]);

    expect(t.open).toEqual([]);
    expect(t.liveOutputs).toEqual([]);
    expect(t.items[1]).toMatchObject({ kind: "tool", done: true, ok: false, output: "已中断" });
    expect(t.items[2]).toMatchObject({ kind: "notice", level: "info", text: "已停止" });
  });
});

describe("myOpenRuns", () => {
  it("returns only open runs initiated by the specified member", () => {
    const t = feed([
      ev(1, "user", { text: "mine", name: "Alice", userId: "u1" }, "r1"),
      ev(2, "user", { text: "theirs", name: "Bob", userId: "u2" }, "r2"),
      ev(3, "user", { text: "mine-done", name: "Alice", userId: "u1" }, "r3"),
      ev(4, "run_end", {}, "r3"),
    ]);

    expect(myOpenRuns(t, "u1")).toEqual(["r1"]);
    expect(myOpenRuns(t, "u2")).toEqual(["r2"]);
    expect(myOpenRuns(t, undefined)).toEqual([]);
  });
});
