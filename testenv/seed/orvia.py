"""把青岫的系统接进 Orvia：统一登录、连接器（按各系统现成 MCP 的默认方式）、几个部门智能体。

在 Orvia 所在机器上运行。ORVIA_ADMIN_EMAIL / ORVIA_ADMIN_PASSWORD 为 Orvia 管理员。
uv run --with requests python seed/orvia.py
"""

import os
import sys

import requests

from common import env

E = env()
H = E["PUBLIC_HOST"]
BASE = os.environ.get("ORVIA_PUBLIC_URL", f"https://{H}:7449")
s = requests.Session()
s.headers.update({"Origin": BASE})


def call(method, path, ok=(200, 201, 204), **kw):
    r = s.request(method, BASE + path, **kw)
    if r.status_code not in ok:
        raise RuntimeError(f"{method} {path}: {r.status_code} {r.text[:300]}")
    return r.json() if r.text else None


CONNECTORS = [
    {"slug": "erp", "name": "青岫 ERP", "template": "custom", "url": "http://erp-mcp.qingxiu.internal:18101/mcp", "transport": "streamable", "auth": "none",
     "description": "客户、订单、发货、发票、采购、库存、生产、员工、项目与售后工单（社区 mcp-server-odoo，服务账号）"},
    {"slug": "wiki", "name": "青岫知识库", "template": "custom", "url": f"https://{H}:7444/mcp", "transport": "streamable", "auth": "user_oauth",
     "description": "公司制度、销售手册、产品与售后手册、会议纪要（Outline 自带 MCP，员工本人授权）"},
    {"slug": "git", "name": "代码托管", "template": "custom", "url": f"https://{H}:7448/mcp", "transport": "streamable", "auth": "user_oauth",
     "description": "研发仓库、议题、合并请求（Gitea 官方 gitea-mcp，员工本人授权）"},
    {"slug": "im", "name": "青岫 IM", "template": "custom", "url": "http://im-mcp.qingxiu.internal:18103/mcp", "transport": "streamable", "auth": "none",
     "description": "公司 IM 的频道与消息（社区 mcp-server-mattermost，机器人令牌）"},
]


# IT 的常见做法：连接器的工具全部启用；有副作用的工具保留 Orvia 默认的「执行前确认」。
# 每一项：名称、描述、连接器、另外打开的能力（智能体的字段名）、提示词。
AGENTS = [
    ("销售助手", "查客户、订单、发货、回款、价格政策", ["erp", "wiki"], ["webSearch"],
     "你是青岫公司的销售助手，服务销售中心的同事。\n- 客户、订单、发货、发票、回款查 ERP；价格政策、折扣审批、渠道政策查知识库。\n- 金额用人民币，标明是否含税（公司报价都含税）。\n- 先给结论，再列依据（单号、文档标题）。"),
    ("售后助手", "查工单、故障代码、备件和客户设备", ["erp", "wiki", "im"], ["computerEnabled"],
     "你是青岫公司的售后助手。\n- 售后工单在 ERP 的「售后服务工单」项目里，客户和订单也在 ERP。\n- 故障代码、安装、保养、固件版本查知识库「售后维修手册」。\n- 回答维修问题时给出可执行的步骤。"),
    ("研发助手", "查代码、议题、固件版本和研发文档", ["git", "wiki"], ["computerEnabled"],
     "你是青岫研发中心的助手。代码、议题、合并请求在代码托管（组织 qingxiu），研发文档和复盘在知识库。回答时附上仓库路径或文档标题。"),
    ("经营助手", "跨系统查经营数据、项目进展和制度", ["erp", "wiki", "git", "im"], ["computerEnabled", "webSearch"],
     "你是青岫总经办的经营助手，帮管理层跨系统汇总信息：销售与回款、库存与生产、项目进展、制度文件。数字以 ERP 为准，写清统计口径和时间范围。"),
]


def main():
    call("POST", "/api/auth/login", json={"email": os.environ["ORVIA_ADMIN_EMAIL"], "password": os.environ["ORVIA_ADMIN_PASSWORD"]})
    cfg = call("GET", "/api/admin/sign-in")
    if not cfg["oidc"]:
        call("PUT", "/api/admin/sign-in/oidc", json={
            "name": "青岫统一登录", "issuer": f"https://{H}:7443/realms/qingxiu", "clientId": "orvia", "clientSecret": E["ORVIA_OIDC_SECRET"],
            "scopes": "openid profile email", "enabled": True})
        print("oidc provider added")
    call("PUT", "/api/admin/sign-in", json={
        "company": cfg["company"], "memberPassword": cfg["memberPassword"], "autoRedirect": cfg["autoRedirect"],
        "autoJoin": True, "allowedDomains": ["qingxiu.example"]})
    existing = {c["slug"]: c for c in call("GET", "/api/admin/connectors") if c.get("slug")}
    for c in CONNECTORS:
        if c["slug"] in existing:
            continue
        r = call("POST", "/api/admin/connectors", json={**c, "enabled": True, "timeoutSeconds": 60})
        print("connector", c["slug"], r.get("id") if isinstance(r, dict) else r)
    for c in call("GET", "/api/admin/connectors"):
        if c.get("slug") in {x["slug"] for x in CONNECTORS}:
            try:
                res = call("POST", f"/api/admin/connectors/{c['id']}/test")
                print("test", c["slug"], str(res)[:300])
            except RuntimeError as e:
                print("test failed", c["slug"], e)
    by_slug = {}
    for c in call("GET", "/api/admin/connectors"):
        if c.get("slug") not in {x["slug"] for x in CONNECTORS}:
            continue
        d = call("GET", f"/api/admin/connectors/{c['id']}")
        if not d["tools"]:
            print("no tools yet (needs authorization):", c["slug"])
            continue
        call("PUT", f"/api/admin/connectors/{c['id']}/tools", json={"tools": [
            {"name": t["name"], "enabled": True, "label": t["label"], "note": t["note"], "confirm": t["confirm"]} for t in d["tools"]]})
        by_slug[c["slug"]] = [t["key"] for t in d["tools"]]
    agents = {a["name"]: a for a in call("GET", "/api/admin/agents")}
    for name, desc, conns, abilities, prompt in AGENTS:
        if any(c not in by_slug for c in conns):
            continue
        body = {"name": name, "description": desc, "systemPrompt": prompt, "tools": ["current_time"] + sum((by_slug[c] for c in conns), []),
                "computerEnabled": "computerEnabled" in abilities, "webSearch": "webSearch" in abilities}
        if name in agents:
            call("PUT", f"/api/admin/agents/{agents[name]['id']}", json=body)
        else:
            call("POST", "/api/admin/agents", json=body)
        print("agent", name, len(body["tools"]), "tools")


if __name__ == "__main__":
    sys.exit(main())
