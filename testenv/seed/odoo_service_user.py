"""ERP 给 AI 接入用的服务账号：企业 IT 常见做法是建一个权限较宽的共享账号（能看全部销售、采购、库存、项目，看不到劳动合同）。"""

from common import env
from odoo_rpc import Odoo

E = env()
o = Odoo()
groups = ["base.group_user", "sales_team.group_sale_salesman_all_leads", "purchase.group_purchase_user", "stock.group_stock_user",
          "mrp.group_mrp_user", "account.group_account_invoice", "project.group_project_user", "hr.group_hr_user"]
vals = {"name": "AI 助手（服务账号）", "login": "ai-connector", "password": E["ODOO_AI_PASSWORD"], "lang": "zh_CN", "tz": "Asia/Shanghai",
        "groups_id": [(6, 0, [o.ref(g) for g in groups])]}
uid = o.one("res.users", [("login", "=", "ai-connector")])
if uid:
    o.write("res.users", uid, vals)
else:
    o.create("res.users", vals, ctx={"no_reset_password": True})
print("ai-connector ready")
