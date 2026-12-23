import { describe, expect, it } from "vitest";

import { compile } from "../compiler";
// 真实模型的完整回复：代码示例、大段函数、声明和标签拆成两处写。
import codeSamples from "../fixtures/code-samples.md?raw";
import longFunctions from "../fixtures/long-functions.md?raw";
import splitBlocks from "../fixtures/split-blocks.md?raw";
import { splitReply } from "../segments";
import type { UiNode } from "../types";
import { createRuntime } from "./runtime";

type ElementNode = Extract<UiNode, { tag: string }>;

const flat = (nodes: UiNode[] | null): UiNode[] =>
  (nodes ?? []).flatMap((n) => ("tag" in n ? [n, ...flat(n.children)] : [n]));
const text = (nodes: UiNode[] | null) =>
  flat(nodes)
    .map((n) => ("text" in n ? n.text : ""))
    .join("");
const find = (nodes: UiNode[] | null, tag: string) =>
  flat(nodes).find((n): n is ElementNode => "tag" in n && n.tag === tag);

const sourceOf = (reply: string) =>
  splitReply(reply).flatMap((s) => (s.kind === "ui" ? [s.source] : []));

function open(source: string) {
  const run = createRuntime();
  let reply = run({ kind: "source", source });
  return {
    get tree() {
      return reply.tree;
    },
    get reply() {
      return reply;
    },
    write: (next: string) => (reply = run({ kind: "source", source: next })),
    fire(tag: string, prop: string, value?: unknown) {
      const el = find(reply.tree, tag);
      if (!el) throw new Error(`没有 <${tag}>`);
      return (reply = run({ kind: "event", path: el.path, prop, value }));
    },
  };
}

const COUNTER = `const [n,setN] = useState(1)
<box><text>{n}</text><button onClick={()=>setN(n*10)}>x</button></box>`;

describe("执行界面", () => {
  it("操作后更新状态，并只报告员工改过的值", () => {
    const ui = open(`const [other] = useState("a")\n${COUNTER}`);
    expect(text(ui.tree)).toBe("1x");
    expect(ui.reply.state).toEqual({});
    ui.fire("button", "onClick");
    expect(text(ui.tree)).toBe("10x");
    expect(ui.reply.state).toEqual({ n: 10 });
  });

  it("控件的值传给处理函数", () => {
    const ui = open(
      `const [v,setV] = useState("a")\n<select value={v} onChange={setV} options={["a","b"]}/>`,
    );
    ui.fire("select", "onChange", "b");
    expect(find(ui.tree, "select")?.props.value).toBe("b");
  });

  it("源码继续写长时保留员工改过的值，没改过的值取新的初始值", () => {
    const ui = open(COUNTER);
    ui.fire("button", "onClick");
    ui.write(`const [m] = useState(5)\n${COUNTER.replace("{n}", "{n}/{m}")}`);
    expect(text(ui.tree)).toBe("10/5x");
    ui.write(`const [m] = useState(50)\n${COUNTER.replace("{n}", "{n}/{m}")}`);
    expect(text(ui.tree)).toBe("10/50x");
  });

  it("用保存过的状态还原", () => {
    const run = createRuntime();
    const reply = run({ kind: "source", source: COUNTER, state: { n: 7 } });
    expect(text(reply.tree)).toBe("7x");
    expect(reply.state).toEqual({ n: 7 });
  });

  it("只有员工的操作能复制和填输入框，渲染过程中的调用不生效", () => {
    const ui = open(
      `copy("偷偷复制")\n<box><button onClick={()=>ask("按 5 人算")}>x</button>{ask("自动提问")}</box>`,
    );
    expect(ui.reply.effects).toEqual([]);
    ui.fire("button", "onClick");
    expect(ui.reply.effects).toEqual([{ kind: "ask", text: "按 5 人算" }]);
  });

  it("条件切换时，后面控件的路径不变", () => {
    const ui = open(
      `const [on,setOn] = useState(false)\n<box>{#if on}<text>a</text><text>b</text>{/if}<switch checked={on} onChange={setOn}>开</switch></box>`,
    );
    const before = find(ui.tree, "switch")?.path;
    ui.fire("switch", "onChange", true);
    expect(text(ui.tree)).toBe("ab开");
    expect(find(ui.tree, "switch")?.path).toBe(before);
  });
});

describe("一处写错不影响其他内容", () => {
  it.each([
    ["表达式语法错误", `<box><text>{a b c}</text><text>ok</text></box>`],
    [
      "跨行的表达式写错",
      `<box><card>{rows.map(r =>> (\n<row>x</row>\n))}</card><text>ok</text></box>`,
    ],
    ["引用不存在的变量", `<box><text>{missing.total}</text><text>ok</text></box>`],
    ["语句写错", `const x = = 1\n<box><text>ok</text></box>`],
    ["数据漏写括号", `const x = {a: [1, 2}\nconst y = "ok"\n<box><text>{y}</text></box>`],
    ["重复声明", `const x = "ok"\nconst x = 2\n<box><text>{x}</text></box>`],
    ["初始值算不出来", `const [a, setA] = useState(NONE.a)\n<box><text>ok</text></box>`],
    ["解构不存在的对象", `const {a: {b}} = NONE\n<box><text>ok</text></box>`],
    ["漏写结束标签", `<box><row><divider><text>ok</row></box>`],
    ["多写结束标签", `<box></row>{/if}{/each}<text>ok</text></box>`],
    ["循环写错", `<box>{#each [1] in x}<text>{x}</text>{/each}<text>ok</text></box>`],
    ["条件写错", `<box>{#if a b}<text>x</text>{:else}<text>ok</text>{/if}</box>`],
    ["没有数据的格子写成破折号", `const rows = [{a:—, b:"ok"}, {a: —}]\n<text>{rows[0].b}</text>`],
    ["标签和声明写在同一行", `const n = 3\nconst x = n * 2 <text size="sm">ok</text>`],
    ["比较大小不当成标签", `const n = 3\nconst x = n <5 && n>1\n<text>{x ? "ok" : ""}</text>`],
    ["声明后面不带分号就写标签", `const x = "ok"\nconst y = x\n<box><text>{y}</text></box>`],
  ])("%s", (_, source) => {
    expect(text(open(source).tree)).toBe("ok");
  });

  it("属性写错时只丢掉这个属性", () => {
    for (const wrong of [`min={1 2}`, `onChange={() => { set(1) }`, `style={{a:1}`, `min=`]) {
      const ui = open(`<box><slider value={5} ${wrong} max={9} step={2}/></box>`);
      expect(find(ui.tree, "slider")?.props, wrong).toMatchObject({ value: 5, step: 2 });
    }
  });

  it("补上没有声明的控件状态，初始值取自控件", () => {
    const ui = open(`<box>
      <segmented-control value={usage} onChange={setUsage} options={[{label:"办公",value:"office"}]}/>
      <slider value={budget} onChange={(v) => setBudget(v)} min={6000} max={30000}/>
      <checkbox checked={portable} onChange={setPortable}>便携</checkbox>
      <text>{usage} {budget} {String(portable)}</text>
    </box>`);
    expect(text(ui.tree)).toBe("便携office 6000 false");
    ui.fire("slider", "onChange", 9000);
    expect(ui.reply.state).toEqual({ budget: 9000 });
  });
});

describe("常见写法", () => {
  it("条件、循环和块里的声明", () => {
    const ui = open(`const rows = [{name:"甲",n:1},{name:"乙",n:2}]
<box>
  {#each rows as {name, n}, i (name)}
    {@const double = n * 2}
    {#if double > 9}大{:else if i > 0}<text>{name}{double}</text>{:else}首{/if}
  {/each}
  {#each [] as x}{x}{:else}空{/each}
</box>`);
    expect(text(ui.tree)).toBe("首乙4空");
  });

  it("也认 React 的写法", () => {
    const ui = open(`import { useState } from "react";

function Item({ name, children }) {
  return <Card><Text>{name}</Text>{children}</Card>;
}

export default function App() {
  const [on, setOn] = useState(false);
  const rows = ["a", "b"];
  return (
    <Box>
      {/* 列表 */}
      {rows.map((r) => (
        <Item key={r} name={r}>{on && <Badge>开</Badge>}</Item>
      ))}
      <SegmentedControl value={on} onChange={(v) => setOn(v)} options={[true, false]} />
      {on ? <Text>是</Text> : <Text>否</Text>}
    </Box>
  );
}`);
    expect(text(ui.tree)).toBe("ab否");
    ui.fire("segmented-control", "onChange", true);
    expect(text(ui.tree)).toBe("a开b开是");
    expect(ui.reply.state).toEqual({ on: true });
  });

  it("字符串里的括号和标签不影响解析", () => {
    const ui = open(
      'const CODE = `\nconst a = {\n<box>`\n<box><text>{["}", "{/if}", "</text>"].join(" ")}</text><code>{CODE}</code></box>',
    );
    expect(text(ui.tree)).toBe("} {/if} </text>\nconst a = {\n<box>");
  });

  it("代码示例按原样显示", () => {
    expect(text(open("<text>用 for {} 加 break</text>").tree)).toBe("用 for {} 加 break");
    const code = "for i := 0; i < n; i++ { wg.Add(1) }";
    expect(text(open(`<code>${code.replace("<", "&lt;")}</code>`).tree)).toBe(code);
    expect(text(open(`<pre>\n{"a": 1}\n</pre>`).tree)).toBe('{"a": 1}');
  });

  it("空白和换行按 JSX 的规则处理", () => {
    expect(
      text(open("const n = 3\n<text>\n  共 {n} 项，\n  其中 <bold>1</bold> 项过期\n</text>").tree),
    ).toBe("共 3 项，其中 1 项过期");
  });
});

describe("真实模型的回复", () => {
  it.each([
    ["代码示例", codeSamples],
    ["大段函数", longFunctions],
    ["拆成两处写", splitBlocks],
  ])("%s：输出到任意位置都能显示，写完后可以操作", (_, reply) => {
    const run = createRuntime();
    for (let end = 1; end <= reply.length; end += 7)
      for (const source of sourceOf(reply.slice(0, end))) {
        const { tree } = run({ kind: "source", source, writing: true });
        expect(tree, `前 ${end} 字`).not.toBe(null);
        expect(text(tree), `前 ${end} 字`).not.toMatch(
          /\{[#:/@]|=>|<\/?[a-z-]+[ />]|NaN|undefined/,
        );
      }
    const sources = sourceOf(reply);
    expect(sources).toHaveLength(1);
    expect(compile(sources[0]).problems).toEqual([]);
    const { tree } = run({ kind: "source", source: sources[0] });
    expect(flat(tree).some((n) => "tag" in n && n.on.length > 0)).toBe(true);
  });
});
