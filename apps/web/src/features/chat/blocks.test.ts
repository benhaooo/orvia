import { describe, expect, it } from "vitest";

import { replyText, toBlocks, type Block } from "./blocks";
import { emptyTimeline } from "./timeline";
import type { Item, Run } from "./types";

type Kind<K extends Item["kind"]> = Extract<Item, { kind: K }>;

const ask = (key: string, rest: Partial<Kind<"user">> = {}): Item => ({
  kind: "user",
  key,
  runId: rest.status ? null : "r1",
  text: key,
  name: "小王",
  userId: "u1",
  via: "web",
  at: "",
  ...rest,
});
let n = 0;
const text = (value: string, runId = "r1"): Item => ({
  kind: "assistant",
  key: `t${++n}`,
  runId,
  text: value,
  done: true,
});
const tool = (name: string, rest: Partial<Kind<"tool">> = {}): Item => ({
  kind: "tool",
  key: name,
  runId: "r1",
  name,
  label: name,
  done: true,
  ok: true,
  output: "",
  ms: 5,
  ...rest,
});
const card = (key: string): Item => ({
  kind: "confirm",
  key,
  runId: "r1",
  actionId: key,
  title: "发消息",
  body: "",
  status: "pending",
});
const notice = (value: string, level: "info" | "error" = "error"): Item => ({
  kind: "notice",
  key: "n1",
  runId: "r1",
  level,
  text: value,
});

const running: Run = { id: "r1", userId: "u1", start: "s" };
const ended: Run = { ...running, end: "e" };
const build = (items: Item[], ...runs: Run[]) =>
  toBlocks({ ...emptyTimeline(), items, runs: Object.fromEntries(runs.map((r) => [r.id, r])) });

/** 把一段段内容写成一行，方便对照。 */
const show = (b: Block) =>
  b.kind === "user"
    ? `${b.item.text}${b.waiting ? "（待处理）" : ""}`
    : [
        b.live ? "进行中" : "回复",
        ...b.steps.map((s) => (s.kind === "tool" ? `[${s.name}]` : `[${s.text}]`)),
        ...b.parts.map((p) => ("text" in p ? p.text : p.kind)),
      ].join(" ");
const shown = (items: Item[], ...runs: Run[]) => build(items, ...runs).map(show);
const replies = (items: Item[], ...runs: Run[]) =>
  build(items, ...runs).filter((b) => b.kind === "reply");

describe("消息和回复的先后", () => {
  it("消息刚发出、run 刚开始时，都显示思考中", () => {
    expect(shown([ask("问", { status: "waiting" })])).toEqual(["问", "进行中"]);
    expect(shown([ask("问")])).toEqual(["问", "进行中"]);
    expect(shown([ask("问")], running)).toEqual(["问", "进行中"]);
    expect(replies([ask("问")], running)[0]).toMatchObject({ runId: "r1", startedAt: "s" });
  });

  it("没有 run 处理的消息后面不显示思考中", () => {
    expect(shown([ask("问", { runId: null })])).toEqual(["问"]);
    expect(shown([ask("问")], ended)).toEqual(["问"]);
  });

  it("有回复在进行时，等待的消息标为待处理，排在最后", () => {
    expect(shown([ask("一"), ask("二", { status: "waiting" }), text("在写")], running)).toEqual([
      "一",
      "进行中 在写",
      "二（待处理）",
    ]);
    expect(shown([ask("一"), ask("二", { status: "waiting" })], running)).toEqual([
      "一",
      "进行中",
      "二（待处理）",
    ]);
  });

  it("取消的消息后面显示已停止，不隔开当时那次回复", () => {
    const cancelled = ask("二", { status: "cancelled" });
    const other: Run = { id: "r3", userId: "u1", start: "s" };
    const late = [ask("三", { runId: "r3" }), text("三的回复", "r3")];
    const want = ["一", "回复 前 后 已停止", "二", "回复 已停止", "三", "进行中 三的回复"];
    const stop = notice("已停止", "info");
    // 推送时取消的消息夹在中间，刷新后排在回复后面，两种顺序显示的一样。
    expect(
      shown([ask("一"), text("前"), cancelled, text("后"), stop, ...late], ended, other),
    ).toEqual(want);
    expect(
      shown([ask("一"), text("前"), text("后"), stop, cancelled, ...late], ended, other),
    ).toEqual(want);
    expect(shown([cancelled])).toEqual(["二", "回复 已停止"]);
    expect(shown([ask("一"), cancelled], running)).toEqual(["一", "进行中", "二", "回复 已停止"]);
  });

  it("中途并入消息时，只有最后一段是进行中的，并显示用时", () => {
    const items = [ask("一"), text("前半段"), ask("二")];
    expect(shown(items, running)).toEqual(["一", "进行中 前半段", "二"]);
    items.push(text("后半段"));
    expect(shown(items, running)).toEqual(["一", "回复 前半段", "二", "进行中 后半段"]);
    const [first, last] = replies(items, ended);
    expect(first).toMatchObject({ writing: false, startedAt: undefined, endedAt: undefined });
    expect(last).toMatchObject({ startedAt: "s", endedAt: "e" });
  });

  it("只有提示的回复也属于它的 run", () => {
    expect(replies([ask("一"), notice("模型超时")], ended)[0]).toMatchObject({
      runId: "r1",
      live: false,
      endedAt: "e",
    });
  });
});

describe("处理过程", () => {
  it("两次工具调用之间说的话放进过程，只有最后的文字是回答", () => {
    const items = [ask("问"), text("先查"), tool("a"), text("再改"), tool("b"), text("完成")];
    expect(shown(items, ended)).toEqual(["问", "回复 [先查] [a] [再改] [b] 完成"]);
  });

  it("文字后面出现工具时，这段文字才移进过程", () => {
    const items = [ask("问"), text("先查")];
    expect(replies(items, running)[0]).toMatchObject({ writing: true, steps: [] });
    items.push(tool("a", { done: false }));
    expect(shown(items, running)).toEqual(["问", "进行中 [先查] [a]"]);
    expect(replies(items, running)[0].writing).toBe(false);
  });

  it("确认卡片留在过程外面", () => {
    expect(shown([ask("问"), text("请确认"), tool("a"), card("c"), tool("b")], running)).toEqual([
      "问",
      "进行中 [请确认] [a] [b] confirm",
    ]);
  });

  it("run 结束时还没完成的工具显示为已中断", () => {
    const items = [ask("问"), tool("a"), tool("b", { done: false, ok: undefined, ms: undefined })];
    expect(replies(items, running)[0].steps[1]).toMatchObject({ done: false });
    const [done, cut] = replies(items, ended)[0].steps;
    expect(done).toMatchObject({ done: true, ok: true, output: "" });
    expect(cut).toMatchObject({ done: true, ok: false, output: "已中断" });
  });
});

describe("可视化内容", () => {
  const ui = "```ui\n<box/>\n```";

  it("带图形的文字留在过程外面，复制时按编号换成文字", () => {
    const [reply] = replies([ask("问"), text(`试算如下\n${ui}`), tool("a"), text("好了")], ended);
    expect(reply.steps).toHaveLength(1);
    expect(replyText(reply, (id) => `[图 ${id}]`)).toBe("试算如下\n\n[图 r1:0]\n\n好了");
  });

  it("一次回复分成几段时，编号接着往下数", () => {
    const items = [ask("一"), text(`${ui}\n${ui}`), ask("二"), text(ui)];
    expect(replies(items, running).map((b) => b.visualStart)).toEqual([0, 2]);
  });
});

it("复制回复时跳过卡片，段落之间空一行", () => {
  const [reply] = replies([ask("问"), text("第一段"), card("c"), text("第二段")], ended);
  expect(replyText(reply, () => "")).toBe("第一段\n\n第二段");
});
