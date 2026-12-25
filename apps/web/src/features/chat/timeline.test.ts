import { describe, expect, it } from "vitest";

import cases from "../../../../server/internal/timeline/testdata/apply.json";
import { apply, canStop, emptyTimeline, fromSnapshot, prependSnapshot } from "./timeline";
import type { Item, Push, Run, Snapshot } from "./types";

const feed = (pushes: unknown[]) =>
  pushes.map((p, i) => ({ id: i + 1, ...(p as object) }) as Push).reduce(apply, emptyTimeline());

const user = (key: string, userId: string, rest: Partial<Item> = {}) =>
  ({
    kind: "user",
    key,
    runId: null,
    userId,
    text: "q",
    name: "",
    via: "web",
    at: "",
    ...rest,
  }) as Item;
const run = (id: string, userId: string, end?: string): Run => ({ id, userId, start: "s", end });

const text = (id: number, delta: string): Push => ({
  id,
  type: "text",
  data: { key: "k", runId: "r", delta },
});
const put = (item: Item, move?: boolean) => ({ type: "put", data: { item, move } });
const timeline = (items: Item[], runs: Run[]) => ({
  ...emptyTimeline(),
  items,
  runs: Object.fromEntries(runs.map((r) => [r.id, r])),
});

// 服务端用同一份用例测试（internal/timeline/timeline_test.go）。
describe("apply 的规则和服务端一致", () => {
  it.each(cases)("$name", ({ pushes, items }) => {
    expect(feed(pushes).items).toEqual(items);
  });
});

describe("apply", () => {
  it("忽略重复和过期的推送", () => {
    const t = [text(2, "你好"), text(2, "重复"), text(1, "过期")].reduce(apply, emptyTimeline());
    expect(t.lastId).toBe(2);
    expect(t.items).toMatchObject([{ text: "你好" }]);
  });

  it("不改动原来的列表", () => {
    const before = feed([put(user("a", "u")), put(user("b", "u"))]);
    const after = apply(before, { id: 3, ...put(user("a", "u"), true) } as Push);
    expect(before.items.map((x) => x.key)).toEqual(["a", "b"]);
    expect(after.items.map((x) => x.key)).toEqual(["b", "a"]);
  });

  it("run 结束时清空正在制作的成品", () => {
    const file = { path: "a.txt", name: "a.txt", size: 1, modified: "now" };
    const t = feed([
      { type: "run", data: run("r", "u") },
      { type: "outputs", data: { files: [file] } },
    ]);
    expect(t.outputs).toEqual([file]);
    const ended = apply(t, { id: 3, type: "run", data: run("r", "u", "e") });
    expect(ended).toMatchObject({ outputs: [], runs: { r: { end: "e" } } });
  });
});

describe("canStop", () => {
  it("正在处理他的消息，或他有消息在等待", () => {
    expect(canStop(timeline([], [run("r", "me")]), "me")).toBe(true);
    expect(canStop(timeline([user("a", "me", { status: "waiting" })], []), "me")).toBe(true);
  });

  it("已经结束、已经取消，或只有别人的，都不算", () => {
    const items = [
      user("a", "me", { status: "cancelled" }),
      user("b", "me", { runId: "r" }),
      user("c", "other", { status: "waiting" }),
    ];
    const runs = [run("r", "me", "e"), run("r2", "other")];
    expect(canStop(timeline(items, runs), "me")).toBe(false);
    expect(canStop(timeline(items, runs), undefined)).toBe(false);
  });
});

describe("快照", () => {
  const snap: Snapshot = {
    items: [{ kind: "assistant", key: "m", runId: "r1", text: "已保存", done: true }],
    runs: { r1: run("r1", "u") },
    outputs: [{ name: "f", path: "f", size: 1, modified: "now" }],
    cursor: 10,
    nextBefore: "r1",
    hasMore: true,
  };

  it("从游标之后接着应用推送", () => {
    const t = fromSnapshot(snap);
    expect(apply(t, text(10, "旧"))).toBe(t);
    expect(apply(t, text(11, "新")).items.map((x) => x.key)).toEqual(["m", "k"]);
  });

  it("加载更早的消息时，不改变游标和当前状态", () => {
    const older: Snapshot = {
      ...snap,
      items: [
        { kind: "assistant", key: "old", runId: "r0", text: "早", done: true },
        ...snap.items,
      ],
      runs: { r0: run("r0", "u", "e"), r1: run("r1", "u", "旧的") },
      outputs: [],
      cursor: 20,
    };
    const t = prependSnapshot(fromSnapshot(snap), older);
    expect(t.items.map((x) => x.key)).toEqual(["old", "m"]);
    expect(t).toMatchObject({ lastId: 10, outputs: snap.outputs });
    expect(t.runs).toEqual({ r0: run("r0", "u", "e"), r1: run("r1", "u") });
  });
});
