import { describe, expect, it } from "vitest";

import { compile } from ".";
import { createRuntime } from "../sandbox/runtime";
import { kebab } from "./text";

it("写错的地方带行号", () => {
  const { problems } = compile(`const a = 1
const b = = 2
<box>
  <text>{a b}</text>
  <row>
</box>`);
  expect(problems.map((p) => p.line)).toEqual([2, 4, 5]);
});

it("漏写 > 时，后面的说明不会被当成属性丢掉", () => {
  const source = `<callout tone="warning" title="两个高风险")
  验收标准不清（4×4=16）最先处理。
</callout>`;
  expect(compile(source).problems.map((p) => p.message)).toEqual(["标签漏写了 >"]);
  const tree = JSON.stringify(createRuntime()({ kind: "source", source }).tree);
  expect(tree).toContain('"title":"两个高风险"');
  expect(tree).toContain("验收标准不清（4×4=16）最先处理。");
});

it("标签名的几种写法都认", () => {
  expect(
    ["TableRow", "tableRow", "table-row", "checkBox", "Textarea", "TextArea"].map(kebab),
  ).toEqual(["table-row", "table-row", "table-row", "checkbox", "textarea", "textarea"]);
});

it("没写完不算写错", () => {
  const source = `const rows = [{ name: "甲" }]
const total = rows.map((r) => { return r.name })
<box gap={4}>
  {#each rows as r}<text color="danger">{r.name}</text>{/each}
  <slider label="人数" value={1} onChange={(v) => { ask("x") }}/>
  {total.length > 0 && <text>有</text>}
</box>`;
  for (let end = 0; end <= source.length; end++)
    expect(compile(source.slice(0, end), true).problems, source.slice(0, end)).toEqual([]);
});

it("声明可以写在两个标签之间，先用后声明也能算出来", () => {
  const source = `const [n, setN] = useState(2)
<slider label="数量" value={n} onChange={setN}/>
<text>合计 {total}</text>
const price = 5
const total = n * price;
{#if total > 5}<text>超了</text>{/if}
function twice(x) { return x * 2 }
<box>
  const [m, setM] = useState(3) // 初始是 3
  // 下面这行是说明
  <text>const 是关键字，{twice(n)}</text>
  {const more = [{v:m}, {v:—}]}
  for (const x of [1, 2]) { more.push({v:x}) }
  more[0].v = 9
  <callout>
    const 在放文字的标签里是文字
  </callout>
  <text>共 {more.length} 条</text>
</box>`;
  const { problems, code } = compile(source);
  expect(problems).toEqual([]);
  const text = JSON.stringify(createRuntime()({ kind: "source", source }).tree);
  expect(text).not.toMatch(/初始是|下面这行/);
  for (const shown of [
    '"10"',
    "超了",
    "const 是关键字，",
    '"4"',
    "const 在放文字的标签里是文字",
    "共 ",
  ])
    expect(text).toContain(shown);
  expect(code).toContain('__state("m"');
  // 写到一半的声明不会露出来。
  for (let end = 0; end <= source.length; end++) {
    const { tree } = createRuntime()({
      kind: "source",
      source: source.slice(0, end),
      writing: true,
    });
    expect(JSON.stringify(tree), source.slice(0, end)).not.toMatch(
      /"text":"[^"]*(?:=|\bf(?:unc)|\bcon?s?$)/,
    );
  }
});

it("循环里的 const 每一项各算各的", () => {
  const source = `<timeline>
  {#each [1,2] as n, i}
    const from = n * 10
    const { to } = { to: from + i }
    {#if to > 10}
      const label = "第" + n
      <event time={from} title={label}/>
    {/if}
  {/each}
</timeline>
<grid columns={2}>
  const total = 7
  <stat label="合计" value={total}/>
</grid>`;
  expect(compile(source).problems).toEqual([]);
  const tree = JSON.stringify(createRuntime()({ kind: "source", source }).tree);
  expect(tree).toContain('"time":20,"title":"第2"');
  expect(tree).toContain('"value":7');
  expect(tree).not.toContain("第1");
  expect(tree).not.toMatch(/"text":"[^"]*const/);
});

it.each(["x, i", "(x, i)", "x, i (x)", "( x , i )"])("循环写成 as %s 都认", (as) => {
  const source = `<box>{#each ["甲","乙"] as ${as}}<text>{x}{i}</text>{/each}</box>`;
  expect(compile(source).problems).toEqual([]);
  const tree = JSON.stringify(createRuntime()({ kind: "source", source }).tree);
  expect(tree.match(/(?<="text":")[^"]*/g)).toEqual(["甲", "0", "乙", "1"]);
});

/** 第一个标签收到的属性；还没显示时为 null。 */
const props = (source: string, writing = true) => {
  const [node] = createRuntime()({ kind: "source", source, writing }).tree ?? [];
  return node && "tag" in node ? node.props : null;
};

describe("没写完的标签", () => {
  it("时序图、甘特图、流程图先用已经写完的几项", () => {
    const written = `<sequence actors={["甲","乙"]} messages={[{from:"甲",to:"乙",label:"一"},{from:"乙",la`;
    expect(props(written)).toEqual({
      actors: ["甲", "乙"],
      messages: [{ from: "甲", to: "乙", label: "一" }],
      unfinished: true,
    });
    expect(props(`<sequence actors={["甲","乙"]} mess`)).toMatchObject({ actors: ["甲", "乙"] });
    expect(props(`<gantt start={1} end={9} tasks={[{name:"a",start:1}`)).toMatchObject({
      end: 9,
      tasks: [{ name: "a", start: 1 }],
    });
    expect(props(`<flow nodes={["甲","乙`)).toMatchObject({ nodes: ["甲"] });
  });

  it("有一条写错时，前面写好的几条留着", () => {
    const source = `<gantt start={1} end={9} tasks={[{name:"a",start:1},{name:"b",start:2,end={3}},{name:"c",start:4}]}/>`;
    expect(compile(source).problems).toHaveLength(1);
    expect(props(source, false)).toEqual({ start: 1, end: 9, tasks: [{ name: "a", start: 1 }] });
  });

  it("参与方没列全之前不画，写完后没有 unfinished", () => {
    expect(props(`<sequence actors={["甲",`)).toBeNull();
    expect(props(`<flow nodes={["甲"]} edges={[]}/>`)).toEqual({ nodes: ["甲"], edges: [] });
  });

  it("输出结束了还缺结尾时，已有的内容照常显示", () => {
    const flow = `<flow nodes={["甲"]} edges={[{from:"甲",to:"乙"},`;
    expect(props(flow, false)).toEqual({ nodes: ["甲"], edges: [{ from: "甲", to: "乙" }] });
    expect(props("<row><text>甲</text>")).toBeNull();
    expect(props("<row><text>甲</text>", false)).toEqual({});
  });

  it("循环体没写完时只画第一项，写完再画其余的", () => {
    const source = "{#each [1,2,3] as n}<card><text>{n}</text></card>{/each}";
    const cards = (end: number) => {
      const { tree } = createRuntime()({
        kind: "source",
        source: source.slice(0, end),
        writing: end < source.length,
      });
      return tree?.length;
    };
    expect(cards(source.indexOf("</card>"))).toBe(1);
    expect(cards(source.length)).toBe(3);
  });

  it("图表先给出标题，不给写了一半的数据；输出中断时不显示", () => {
    const source = `<chart type="pie" series={[{key:"v",label:"占比"}]} data={[{name:"a",v:1},{name:`;
    expect(props(source)).toEqual({
      type: "pie",
      series: [{ key: "v", label: "占比" }],
      unfinished: true,
    });
    expect(props(source, false)).toBeNull();
  });

  it("其他标签等写完再显示", () => {
    expect(props(`<slider value={5} min={1} ma`)).toBeNull();
    expect(props(`<chart data={[{name:"a",v:1},{name:`)).toBeNull();
  });
});
