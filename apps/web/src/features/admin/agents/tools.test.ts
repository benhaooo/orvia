import { expect, test } from "vitest";

import type { FeishuTool, ToolCatalog } from "../types";
import { groupsOf } from "./tools";

const feishuTool = (name: string, enabled: boolean): FeishuTool => ({
  name,
  label: name,
  description: "",
  identity: "员工本人",
  confirm: false,
  scopes: [],
  enabled,
  note: "",
});

const catalog = (feishu: ToolCatalog["feishu"]): ToolCatalog => ({
  general: [
    {
      name: "create_scheduled_task",
      label: "",
      description: "",
      identity: "员工本人",
      confirm: true,
    },
  ],
  feishu,
  connectors: [],
});

test("feishu is its own group with only the tools the admin keeps on", () => {
  const groups = groupsOf(
    catalog([feishuTool("search_docs", true), feishuTool("read_chat", false)]),
  );
  expect(groups.map((g) => [g.title, g.tools.map((t) => t.name)])).toEqual([
    ["通用", ["create_scheduled_task"]],
    ["飞书", ["search_docs"]],
  ]);
});

test("no feishu group before feishu is connected", () => {
  expect(groupsOf(catalog(null)).map((g) => g.id)).toEqual(["general"]);
});
