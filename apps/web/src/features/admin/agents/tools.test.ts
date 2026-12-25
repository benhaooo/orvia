import { expect, test } from "vitest";

import type { FeishuTool, ToolCatalog, ToolDefinition } from "../types";
import { abilitySummary, countOn, defaultTools, groupsOf, isOn, turn } from "./tools";

const definition = (name: string): ToolDefinition => ({
  name,
  label: name,
  description: "",
  identity: "员工本人",
  confirm: false,
  default: true,
});

const feishuTool = (name: string, enabled: boolean): FeishuTool => ({
  ...definition(name),
  scopes: [],
  enabled,
  note: "",
});

const catalog = (feishu: ToolCatalog["feishu"]): ToolCatalog => ({
  general: [definition("current_time"), { ...definition("list_scheduled_tasks"), default: false }],
  feishu,
  feishuEnabled: true,
  connectors: [],
});

const connected = catalog([feishuTool("search_docs", true), feishuTool("read_chat", false)]);

const agent = {
  tools: ["current_time", "search_docs", "read_chat", "crm__closed"],
  computerEnabled: false,
  webSearch: false,
  visuals: false,
};

test("feishu is its own group with only the tools the admin keeps on", () => {
  expect(groupsOf(connected).map((g) => [g.title, g.tools.map((t) => t.name)])).toEqual([
    ["通用", ["current_time", "list_scheduled_tasks", "webSearch", "visuals"]],
    ["飞书", ["search_docs"]],
  ]);
});

test("no feishu group before feishu is connected", () => {
  expect(groupsOf(catalog(null)).map((g) => g.id)).toEqual(["general"]);
});

// 回归：以前没有接入飞书时，新建的智能体也勾着飞书工具。
test("a new agent starts with the default tools that can be used", () => {
  expect(defaultTools(catalog(null))).toEqual(["current_time"]);
  expect(defaultTools(connected)).toEqual(["current_time", "search_docs"]);
});

test("abilities that are not tools are fields of the agent", () => {
  const on = turn(agent, ["current_time", "webSearch", "visuals"], true);
  expect(on).toEqual({ ...agent, webSearch: true, visuals: true });
  expect(turn(on, ["current_time", "webSearch"], false)).toEqual({
    ...agent,
    tools: ["search_docs", "read_chat", "crm__closed"],
    visuals: true,
  });
  expect([isOn(on, "webSearch"), isOn(agent, "webSearch"), isOn(agent, "search_docs")]).toEqual([
    true,
    false,
    true,
  ]);
});

// 关着的工具留在智能体上，重新打开后照常可用；但现在用不了，所以不算数。
test("tools that are off are kept but not counted", () => {
  const groups = groupsOf(connected);
  const a = { ...agent, computerEnabled: true, webSearch: true };
  expect(countOn(a, groups)).toBe(4);
  expect(abilitySummary(a, groups)).toBe("通用 2 项 · 电脑 · 飞书 1 项");
  const all = groups.flatMap((g) => g.tools.map((t) => t.name));
  expect(turn(a, all, false).tools).toEqual(["read_chat", "crm__closed"]);
});
