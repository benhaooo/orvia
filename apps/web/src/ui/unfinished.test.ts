import { describe, expect, it } from "vitest";

import { closeUnfinished } from "./unfinished";

describe("closeUnfinished", () => {
  it.each([
    ["这是**重点", "这是**重点**"],
    ["这是**重点*", "这是**重点**"],
    ["这是*斜体", "这是*斜体*"],
    ["运行 `ls -l", "运行 `ls -l`"],
    ["**先跑 `ls", "**先跑 `ls`**"],
    ["~~旧价", "~~旧价~~"],
  ])("补上没写完的标记：%s", (text, want) => {
    expect(closeUnfinished(text)).toBe(want);
  });

  it.each([
    ["这是**", "这是"],
    ["先运行 `", "先运行"],
    ["见[", "见"],
  ])("后面还没有字的标记先不显示：%s", (text, want) => {
    expect(closeUnfinished(text)).toBe(want);
  });

  it.each([
    "这是**“重点”**内容",
    "**注意：**请先备份",
    "运行**`ls`**命令",
    "这是*“斜体”*内容",
    "3~5天，10~20元",
    "- > 25 分",
    "如果 a <b 就停",
    "```python\na = b ** 2",
    "占位符〓和**汉字**都不变",
  ])("已经写完的内容不变：%s", (text) => {
    expect(closeUnfinished(text)).toBe(text);
  });
});
