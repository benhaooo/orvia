import { describe, expect, it } from "vitest";

// 智能体照着这段提示词写界面，里面的示例必须能运行。
import prompt from "../../../../server/internal/tools/visuals.md?raw";
import { compile } from "./compiler";
import { createRuntime } from "./sandbox/runtime";
import { countVisuals, splitReply } from "./segments";

const UI = "```ui\n<box>\n</box>\n```";

describe("切分回复", () => {
  it("把界面和前后的文字分开", () => {
    expect(splitReply(`先看结论。\n\n${UI}\n\n补充说明。`)).toEqual([
      { kind: "markdown", text: "先看结论。\n" },
      { kind: "ui", source: "<box>\n</box>", closed: true },
      { kind: "markdown", text: "\n补充说明。" },
    ]);
  });

  it("界面还在输出时 closed 为 false", () => {
    expect(splitReply("```ui\n<box>")).toEqual([{ kind: "ui", source: "<box>", closed: false }]);
  });

  it("普通代码块原样保留，里面的 ```ui 不当作界面", () => {
    const text = `\`\`\`\`markdown\n${UI}\n\`\`\`\`\n\n\`\`\`js\nui()\n\`\`\``;
    expect(splitReply(text)).toEqual([{ kind: "markdown", text }]);
    expect(countVisuals(text)).toBe(0);
  });

  it("声明和标签拆开写时拼成一个界面", () => {
    const source = "const a = 1\n<box>\n  {a}\n</box>";
    const [declare, ...tags] = source.split("\n");
    const box = tags.join("\n");
    const whole = [{ kind: "ui", source, closed: true }];
    expect(splitReply(`\`\`\`ui\n${declare}\n\`\`\`\n\n\`\`\`ui\n${box}\n\`\`\``)).toEqual(whole);
    expect(splitReply(`\`\`\`ui\n${declare}\n\`\`\`\n\n${box}`)).toEqual(whole);
    expect(countVisuals(`\`\`\`ui\n${box}\n\`\`\`\n\n\`\`\`ui\n${box}\n\`\`\``)).toBe(2);
  });

  it("代码块写成 <ui> 标签也认", () => {
    const text = `甲\n\n<ui>\n<box>\n\n\`\`\`\n</box>\n</ui>\n\n乙`;
    expect(splitReply(text)).toEqual([
      { kind: "markdown", text: "甲\n" },
      { kind: "ui", source: "<box>\n\n```\n</box>", closed: true },
      { kind: "markdown", text: "\n乙" },
    ]);
    for (let end = 0; end <= text.length; end++)
      for (const s of splitReply(text.slice(0, end)))
        expect(s.kind === "ui" ? s.source : s.text, text.slice(0, end)).not.toMatch(/<\/?u|<\/$/);
  });

  it("直接写在正文里的标签也当作图形", () => {
    const callout = '<callout tone="info" title="注意">先备份</callout>';
    const flow = '<flow nodes={[\n  {id:"a",label:"甲"}\n]} edges={[]}/>';
    const steps = '<steps>\n  <step title="一"/>\n  <step title="二">说明</step>\n</steps>';
    const nested = "<box>\n<box>\n甲\n</box>\n</box>";
    for (const tag of [callout, flow, steps, nested])
      expect(splitReply(`前文\n\n${tag}\n\n后文`)).toEqual([
        { kind: "markdown", text: "前文\n" },
        { kind: "ui", source: tag, closed: true },
        { kind: "markdown", text: "\n后文" },
      ]);
    expect(splitReply("用 <callout> 标签\n\n<table><tr></tr></table>")).toHaveLength(1);
    expect(splitReply("前文\n<cal")).toEqual([{ kind: "markdown", text: "前文" }]);
  });

  it("代码块的开头还没写完时先不显示", () => {
    for (const partial of ["`", "``", "```", "```u"])
      expect(splitReply(`结论\n${partial}`)).toEqual([{ kind: "markdown", text: "结论" }]);
  });
});

it("提示词里的示例都能运行，没有写错的地方", () => {
  const examples = splitReply(prompt).flatMap((s) => (s.kind === "ui" ? [s.source] : []));
  expect(examples).toHaveLength(3);
  const drawn = examples.map((source) => {
    expect(compile(source).problems).toEqual([]);
    return JSON.stringify(createRuntime()({ kind: "source", source }).tree);
  });
  expect(drawn[0]).toContain('"tag":"flow"');
  for (const tag of ["segmented-control", "slider", "stat", "chart", "button"])
    expect(drawn[1]).toContain(`"tag":"${tag}"`);
  expect(drawn[2].match(/"heat":/g)).toHaveLength(10);
});
