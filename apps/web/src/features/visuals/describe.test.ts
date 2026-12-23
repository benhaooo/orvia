import { describe as group, expect, it } from "vitest";

import { describe } from "./describe";
import { createRuntime } from "./sandbox/runtime";

group("describe", () => {
  it("写出控件的当前值、算出来的数字和图表数据，不写按钮", () => {
    const { tree } = createRuntime()({
      kind: "source",
      state: { people: 40, plan: 2 },
      source: `const [people,setPeople] = useState(20)
const [plan,setPlan] = useState(1)
const [hotel,setHotel] = useState(false)
<box>
  <row><title>团建</title><badge>{people} 人</badge></row>
  <slider label="人数" value={people} onChange={setPeople} suffix=" 人"/>
  <segmented-control label="天数" value={plan} onChange={setPlan} options={[{label:"一天",value:1},{label:"两天",value:2}]}/>
  <switch checked={hotel} onChange={setHotel}>含住宿</switch>
  <card><caption>总费用</caption><title>¥{(people * 100).toLocaleString()}</title></card>
  <table><table-row><table-cell>餐饮</table-cell><table-cell>¥{people * 80}</table-cell></table-row></table>
  <chart type="bar" x="name" series={[{key:"cost",label:"费用",prefix:"¥"}]} data={[{name:"餐饮",cost:3200},{name:"交通"}]}/>
  <button onClick={() => copy("x")}>复制</button>
</box>`,
    });
    expect(describe(tree!).split("\n")).toEqual([
      "团建",
      "40 人",
      "人数：40 人",
      "天数：两天",
      "含住宿：否",
      "总费用",
      "¥4,000",
      "餐饮 | ¥3200 |",
      "图表「费用」：餐饮 ¥3,200、交通 —",
    ]);
  });

  it("行列对齐的网格一行写成一行，没有文字的格子写悬停说明", () => {
    const { tree } = createRuntime()({
      kind: "source",
      source: `<grid columns={[1.5,1,1]}>
  <text></text><caption>周一</caption><caption>周二</caption>
  <caption>大厅</caption><box background="blue" heat={0.4}>12</box><box background="blue" hint="没有开放"/>
  <box span={3}><bold>合计</bold> 12</box>
</grid>`,
    });
    expect(describe(tree!).split("\n")).toEqual([
      "| 周一 | 周二",
      "大厅 | 12 | 没有开放",
      "合计 12",
    ]);
  });

  it("内容很长时截断", () => {
    const long = describe([{ path: "0", text: "字".repeat(5000) }], 1500);
    expect(long.length).toBeLessThan(2000);
    expect(long.endsWith("…")).toBe(true);
  });

  it("图形写成能读懂的文字", () => {
    const { tree } = createRuntime()({
      kind: "source",
      source: `<box>
  <stat label="收入" value="¥10 万" change="+5%"/>
  <callout tone="warning" title="注意">先备份</callout>
  <steps><step title="申请" note="1 天">填表</step><step title="审批"/></steps>
  <flow nodes={[{id:"a",label:"甲"},{id:"b",label:"乙"}]} edges={[{from:"a",to:"b",label:"转交"},{from:"b",to:"丙"}]}/>
  <sequence actors={[{id:"c",label:"客户端"},"服务器"]} messages={[{from:"c",to:"服务器",label:"请求"},{from:"服务器",label:"查库"},{from:"服务器",to:"客户端",label:"结果"}]}/>
  <gantt tasks={[{name:"设计",start:2,end:4},{name:"上线",start:5}]}/>
</box>`,
    });
    expect(describe(tree!).split("\n")).toEqual([
      "收入 ¥10 万 +5%",
      "注意 先备份",
      "申请 1 天 填表",
      "审批",
      "流程图：甲 → 乙（转交）；乙 → 丙",
      "时序图：客户端 → 服务器：请求；服务器：查库；服务器 → 客户端：结果",
      "甘特图：设计 第 2–4 周；上线 第 5 周",
    ]);
  });
});
