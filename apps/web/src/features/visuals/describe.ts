import type { UiNode } from "./types";
import { chartModel } from "./view/chart/model";
import { exchangeModel } from "./view/exchange";
import { flowModel } from "./view/flow/model";
import { rowsOf, spanOf, tracks } from "./view/grid";
import { measure, number, options, text, type ElementNode } from "./view/props";
import { scheduleModel } from "./view/schedule";

/** 这些标签另起一行，其余的和前后文字接在一起。 */
const LINES = new Set(["row", "table-row", "list-item", "text", "title"]);
/** 这些标签的内容写在属性里。 */
const STORY = new Set(["stat", "callout", "step", "event"]);

/**
 * 把当前显示的内容写成文字。复制回复时用；员工改了控件后也用它告诉模型，
 * 因为总价这类数字已经算好，模型自己再算容易出错。
 */
export function describe(tree: UiNode[], limit = Infinity): string {
  const all = tree
    .map(node)
    .join("")
    .split("\n")
    .map((line) => line.replace(/\s+/g, " ").trim())
    .filter(Boolean)
    .join("\n");
  return all.length > limit ? `${all.slice(0, limit)}…` : all;
}

function node(n: UiNode): string {
  if ("text" in n) return n.text;
  const inside = n.children.map(node).join("");
  switch (n.tag) {
    case "button":
    case "icon":
      return "";
    case "br":
      return "\n";
    case "grid":
      return grid(n) ?? `${inside} `;
    case "chart":
      return `\n${chart(n.props)}\n`;
    case "flow":
      return `\n${flow(n.props)}\n`;
    case "sequence":
      return `\n${sequence(n.props)}\n`;
    case "gantt":
      return `\n${gantt(n.props)}\n`;
    case "checkbox":
    case "switch": {
      const on = n.props.checked ?? n.props.value;
      return `\n${text(n.props.label) ?? inside}：${on ? "是" : "否"}\n`;
    }
  }
  if (n.on.includes("onChange")) {
    const chosen = options(n.props.options).find((o) => o.value === n.props.value)?.label;
    const label = text(n.props.label);
    return `\n${label ? `${label}：` : ""}${chosen ?? value(n.props)}\n`;
  }
  if (STORY.has(n.tag)) {
    const { time, title, label, value: v, change, note } = n.props;
    const parts = [time, title, label, v, change, note, inside].map((x) => text(x)?.trim());
    return `\n${parts.filter(Boolean).join(" ")}\n`;
  }
  // 格子只有颜色时，内容在悬停说明里。
  if (n.tag === "box" && !inside.trim()) return `${text(n.props.hint) ?? ""} `;
  if (n.tag === "card" || n.tag === "box")
    return `\n${[text(n.props.title), inside].filter(Boolean).join("\n")}\n`;
  if (n.tag === "table-cell") return `${inside} | `;
  return LINES.has(n.tag) ? `\n${inside}\n` : `${inside} `;
}

const flat = (c: UiNode) => node(c).replace(/\s+/g, " ").trim();

/** 行列对齐的网格按行写，一行一行地读才知道每格属于哪一列。 */
function grid(n: ElementNode): string | undefined {
  const { shares, fixed } = tracks(n);
  if (!fixed) return undefined;
  const rows = rowsOf(n)?.map((r) => r.children) ?? [[]];
  if (!rowsOf(n)) {
    let at = 0;
    for (const c of n.children) {
      if (at > 0 && at % shares.length === 0) rows.push([]);
      rows.at(-1)!.push(c);
      at += "tag" in c ? spanOf(c.props) : 1;
    }
  }
  return `\n${rows.map((r) => r.map(flat).join(" | ")).join("\n")}\n`;
}

function value(props: Record<string, unknown>): string {
  const v = number(props.value);
  return v === undefined ? (text(props.value) ?? "") : measure(props, v);
}

function chart(props: Record<string, unknown>): string {
  const model = chartModel(props);
  if (!model || model.rows.length === 0) return "";
  return model.series
    .map((s, k) => {
      const values = model.rows.map(
        (r) => `${r.name} ${r.values[k] === null ? "—" : s.format(r.values[k])}`,
      );
      return `图表「${s.label}」：${values.join("、")}`;
    })
    .join("\n");
}

function flow(props: Record<string, unknown>): string {
  const model = flowModel(props);
  if (!model) return "";
  const names = new Map(
    model.nodes.map((n) => [
      n.id,
      n.items.length > 0 ? `${n.label}（${n.items.join("、")}）` : n.label,
    ]),
  );
  const edges = model.edges.map(
    (e) => `${names.get(e.from)} → ${names.get(e.to)}${e.label ? `（${e.label}）` : ""}`,
  );
  return `流程图：${(edges.length > 0 ? edges : [...names.values()]).join("；")}`;
}

function sequence(props: Record<string, unknown>): string {
  const model = exchangeModel(props);
  if (!model || model.messages.length === 0) return "";
  const messages = model.messages.map((m) =>
    m.from === m.to
      ? `${model.actors[m.from]}：${m.label}`
      : `${model.actors[m.from]} → ${model.actors[m.to]}：${m.label}`,
  );
  return `时序图：${messages.join("；")}`;
}

function gantt(props: Record<string, unknown>): string {
  const model = scheduleModel(props);
  return model ? `甘特图：${model.tasks.map((t) => `${t.name} ${t.range}`).join("；")}` : "";
}
