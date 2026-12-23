import { describe, expect, it } from "vitest";

import { fit, layout, queue, type FlowLayout } from "./layout";
import { flowModel } from "./model";

const chain = (n: number) =>
  flowModel({ edges: Array.from({ length: n }, (_, i) => [`第 ${i + 1} 步`, `第 ${i + 2} 步`]) })!;

const overlaps = ({ nodes }: FlowLayout) =>
  nodes.some((a, i) =>
    nodes
      .slice(i + 1)
      .some(
        (b) =>
          a.x < b.x + b.width &&
          b.x < a.x + a.width &&
          a.y < b.y + b.height &&
          b.y < a.y + a.height,
      ),
  );

const layer = (items: unknown[]) =>
  layout(flowModel({ nodes: [{ id: "层", items }], edges: [["层", "下一层"]] })!, "down");

/** 穿过节点的连线。每一段都是横的或竖的，拐角在磨圆之前的位置上。 */
const crossed = ({ nodes, edges }: FlowLayout) =>
  edges.filter(({ path }) => {
    const points = [...path.matchAll(/[MLQ]([\d.]+) ([\d.]+)/g)].map((m) => [+m[1], +m[2]]);
    return points.slice(1).some(([x2, y2], i) => {
      const [x1, y1] = points[i];
      return nodes.some(
        (n) =>
          Math.min(x1, x2) < n.x + n.width - 1 &&
          Math.max(x1, x2) > n.x + 1 &&
          Math.min(y1, y2) < n.y + n.height - 1 &&
          Math.max(y1, y2) > n.y + 1,
      );
    });
  });

describe("流程图", () => {
  it("补上连线里用到、但没列出来的节点，丢掉不完整的连线", () => {
    const model = flowModel({
      nodes: ["甲", { id: "b", label: "乙", decision: true }],
      edges: [{ from: "甲", to: "b" }, ["b", "丙", "通过"], { from: "甲" }, null],
    });
    expect(model?.nodes.map((n) => n.label)).toEqual(["甲", "乙", "丙"]);
    expect(model?.edges).toMatchObject([{ to: "b" }, { to: "丙", label: "通过" }]);
    expect(flowModel({ nodes: [] })).toBeNull();
  });

  it("放得下时横排，放不下时改为竖排", () => {
    expect(fit(chain(3), 640).width).toBeGreaterThan(fit(chain(3), 640).height);
    const narrow = fit(chain(8), 640);
    expect(narrow.width).toBeLessThan(narrow.height);
  });

  it("没写完时节点依次排开，后来的不挤开前面的", () => {
    const names = ["提交申请", "主管审批", "财务总监审批", "财务打款", "归档"];
    const at = (n: number) => queue(flowModel({ nodes: names.slice(0, n) })!, 300);
    expect(overlaps(at(5))).toBe(false);
    for (const n of [1, 2, 3, 4]) expect(at(5).nodes.slice(0, n)).toEqual(at(n).nodes);
  });

  it("没有连线时节点依次排开，放不下就换行", () => {
    const nodes = Array.from({ length: 6 }, (_, i) => `第 ${i + 1} 种固定的班次安排`);
    const drawn = fit(flowModel({ nodes })!, 400);
    expect(drawn.width).toBeLessThanOrEqual(400);
    expect(overlaps(drawn)).toBe(false);
  });

  it("主线排成直线，跳过和退回的线从旁边绕", () => {
    const drawn = layout(
      flowModel({
        edges: [
          ["提交", "主管审批"],
          ["主管审批", "超过 5000？", "通过"],
          ["主管审批", "退回修改", "驳回"],
          ["退回修改", "提交", "改好后重新提交"],
          ["超过 5000？", "总监审批", "是"],
          ["超过 5000？", "打款", "否"],
          ["总监审批", "打款"],
        ],
      })!,
      "down",
    );
    const middle = (id: string) => {
      const n = drawn.nodes.find((b) => b.node.id === id)!;
      return Math.round(n.x + n.width / 2);
    };
    const main = ["提交", "主管审批", "超过 5000？", "总监审批", "打款"].map(middle);
    expect(new Set(main).size).toBe(1);
    expect(middle("退回修改")).not.toBe(main[0]);
    expect(crossed(drawn)).toEqual([]);
  });

  it("两支一样长时，分叉和汇合都居中", () => {
    const drawn = layout(
      flowModel({
        edges: ["甲", "乙"].flatMap((v) => [
          ["开始", v],
          [v, "结束"],
        ]),
      })!,
      "down",
    );
    const [start, left, right, end] = ["开始", "甲", "乙", "结束"].map((id) => {
      const n = drawn.nodes.find((b) => b.node.id === id)!;
      return n.x + n.width / 2;
    });
    expect(start).toBeCloseTo((left + right) / 2, 0);
    expect(end).toBeCloseTo((left + right) / 2, 0);
  });

  it("几个节点都连到同样的下级时合成一条总线", () => {
    const edges = ["订单", "库存", "支付", "会员"].flatMap((a) =>
      ["数据库", "缓存"].map((b) => [a, b]),
    );
    const { edges: drawn } = layout(flowModel({ edges })!, "down");
    // 横线都在同一个高度上。
    const turns = drawn.flatMap((e) => /Q[\d.]+ ([\d.]+)/.exec(e.path)?.[1] ?? []);
    expect(turns.length).toBeGreaterThan(3);
    expect(new Set(turns).size).toBe(1);
  });

  it("手机上收紧间距、折行标签", () => {
    const model = flowModel({
      direction: "down",
      edges: [
        ["CTO", "平台组"],
        ["CTO", "业务组", "直接汇报"],
        ["CTO", "数据组"],
        ["测试组", "业务组", "日常工作虚线汇报"],
      ],
    })!;
    expect(fit(model, 580).width).toBeGreaterThan(290);
    expect(fit(model, 290).width).toBeLessThanOrEqual(290);
    const heights = (width: number) => fit(model, width).edges.map((e) => e.label?.height);
    expect(heights(580)).toEqual([undefined, 19, undefined, 19]);
    expect(heights(290)[3]).toBe(36);
  });

  it("节点里的几项放得下时排成一行，放不下时换行", () => {
    expect(layer(["订单", "库存", { label: "支付" }]).nodes[0].rows).toEqual([
      ["订单", "库存", "支付"],
    ]);
    const many = layer(Array.from({ length: 12 }, (_, i) => `服务 ${i + 1}`)).nodes[0];
    expect(many.rows.length).toBeGreaterThan(1);
    expect(many.rows.flat()).toHaveLength(12);
  });

  it("同一层的节点按给出的先后排列", () => {
    const model = flowModel({ edges: ["平台组", "业务组", "数据组"].map((t) => ["CTO", t]) })!;
    const xs = layout(model, "down")
      .nodes.slice(1)
      .map((n) => n.x);
    expect(xs).toEqual(xs.toSorted((a, b) => a - b));
  });

  it("有分支、回路和多条连线时，节点也不重叠", () => {
    const model = flowModel({
      edges: [
        ["提交", "检查"],
        ["检查", "通过", "是"],
        ["检查", "退回", "否"],
        ["退回", "提交", "修改后重新提交"],
        ["通过", "归档"],
        ["通过", "通知"],
        ["通知", "归档"],
      ],
    })!;
    for (const direction of ["right", "down"] as const) {
      const drawn = layout(model, direction);
      expect(overlaps(drawn)).toBe(false);
      expect(crossed(drawn)).toEqual([]);
      expect(drawn.edges.filter((e) => e.label)).toHaveLength(3);
    }
  });
});
