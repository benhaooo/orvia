import { describe, expect, it } from "vitest";

import { reveal, split } from "./reveal";

const text = (value: string, start: number) => ({
  type: "text" as const,
  value,
  position: {
    start: { line: 1, column: 1, offset: start },
    end: { line: 1, column: 1, offset: start + value.length },
  },
});
const p = (value: string, start: number, tagName = "p") => ({
  type: "element" as const,
  tagName,
  properties: {},
  children: [text(value, start)],
  position: text(value, start).position,
});
const texts = (node: { children: unknown[] }) =>
  node.children.map((c) => {
    const span = c as { tagName?: string; children?: { value: string }[] };
    return span.tagName === "span" ? [span.children?.[0].value] : c;
  });

describe("split", () => {
  it("按每次更新的位置切开，已有的分段不随后续更新变化", () => {
    expect(split("一二三四五", 0, [2, 4, 5])).toEqual(["一二", "三四", "五"]);
    expect(split("一二三四五六七", 0, [2, 4, 5, 7])).toEqual(["一二", "三四", "五", "六七"]);
  });

  it("从原文中间开始的文字按它自己的位置切", () => {
    expect(split("三四五", 2, [1, 2, 4, 5])).toEqual(["三四", "五"]);
  });

  it("不切开表情", () => {
    expect(split("a😀b", 0, [2, 4])).toEqual(["a😀", "b"]);
  });
});

describe("reveal", () => {
  it("正在写的段落按更新分段，写完一阵子的段落恢复成普通文字", () => {
    const cuts = Array.from({ length: 14 }, (_, i) => i + 1);
    const done = p("一", 0);
    const writing = p("二三", 10);
    reveal(cuts)({ children: [done, writing] });
    expect(done.children).toEqual([text("一", 0)]);
    expect(texts(writing)).toEqual([["二"], ["三"]]);
  });

  it("不动代码块", () => {
    const pre = p("ls", 0, "pre");
    reveal([1, 2])({ children: [pre] });
    expect(pre.children).toEqual([text("ls", 0)]);
  });
});
