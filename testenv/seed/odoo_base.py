"""Odoo 主数据：公司、模块、部门员工、ERP 账号、销售团队、客户、供应商、产品、物料清单、期初库存。

uv run python seed/odoo_base.py [step...]
"""

import sys

from common import company, env, save
from odoo_rpc import Odoo, E

D = company()
PEOPLE = {p["no"]: p for p in D["people"]}
DEPTS = {d["code"]: d for d in D["departments"]}

MODULES = ["contacts", "crm", "sale_management", "sale_stock", "sale_crm", "purchase", "purchase_stock", "stock", "mrp",
           "account", "hr", "hr_holidays", "hr_expense", "project", "hr_timesheet", "calendar", "sale_project", "hr_skills", "hr_contract"]


def admin():
    try:
        return Odoo()
    except RuntimeError:
        o = Odoo(password="admin")
        o.write("res.users", o.uid, {"password": E["ODOO_ADMIN_PASSWORD"]})
        return Odoo()


def step_company(o):
    cn = o.one("res.country", [("code", "=", "CN")])
    cny = o.call("res.currency", "search", [("name", "=", "CNY")], ctx={"active_test": False})[0]
    o.write("res.currency", cny, {"active": True})
    js = o.one("res.country.state", [("country_id", "=", cn), ("code", "=", "JS")])
    c = D["company"]
    o.write("res.company", 1, {"name": c["name"], "street": c["address"], "city": "苏州", "state_id": js, "country_id": cn,
                               "phone": c["phone"], "vat": c["tax_id"], "currency_id": cny, "email": f"info@{D['domain']}",
                               "website": "https://www.qingxiu.example"})
    o.write("res.users", o.uid, {"lang": "zh_CN", "tz": "Asia/Shanghai", "name": "ERP 管理员"})


def step_modules(o):
    ids = o.search("ir.module.module", [("name", "in", MODULES), ("state", "!=", "installed")])
    if ids:
        o.call("ir.module.module", "button_immediate_install", ids)
    print("installed", MODULES)


def step_settings(o):
    groups = ["uom.group_uom", "stock.group_stock_multi_locations", "product.group_product_variant",
              "sale.group_discount_per_so_line", "account.group_account_user", "analytic.group_analytic_accounting"]
    user_group = o.ref("base.group_user")
    o.write("res.groups", user_group, {"implied_ids": [(4, o.ref(g)) for g in groups if o.ref(g)]})
    o.write("res.company", 1, {"account_use_credit_limit": True})
    # 中国企业报价一般是含税价：把默认销项、进项税改为含税
    for t in o.read("account.tax", [("amount", "in", [13, 9, 6]), ("amount_type", "=", "percent")], ["id"]):
        o.write("account.tax", t["id"], {"price_include_override": "tax_included"})
    wh = o.one("stock.warehouse", [])
    o.write("stock.warehouse", wh, {"name": "苏州总仓", "code": "SZ"})
    print("settings done")


def step_uom(o):
    unit_cat = o.ref("uom.product_uom_categ_unit")
    uoms = {}
    for name in sorted({p["uom"] for p in D["products"]}):
        uid = o.one("uom.uom", [("name", "=", name), ("category_id", "=", unit_cat)])
        if not uid:
            uid = o.create("uom.uom", {"name": name, "category_id": unit_cat, "uom_type": "bigger", "factor_inv": 1.0, "rounding": 1.0})
        uoms[name] = uid
    return uoms


def step_hr(o):
    dept_ids = {}
    for d in D["departments"]:
        vals = {"name": d["name"]}
        if d["parent"]:
            vals["parent_id"] = dept_ids[d["parent"]]
        dept_ids[d["code"]] = o.one("hr.department", [("name", "=", d["name"])]) or o.create("hr.department", vals)
    jobs = {}
    for p in D["people"]:
        key = (p["title"], p["dept"])
        if key not in jobs:
            jobs[key] = o.one("hr.job", [("name", "=", p["title"]), ("department_id", "=", dept_ids[p["dept"]])]) or \
                o.create("hr.job", {"name": p["title"], "department_id": dept_ids[p["dept"]]})
    locs = {}
    for code, name in D["offices"].items():
        locs[code] = o.one("hr.work.location", [("name", "=", name)]) or o.create("hr.work.location", {
            "name": name, "location_type": "office", "address_id": o.call("res.company", "read", [1], ["partner_id"])[0]["partner_id"][0]})
    return dept_ids, jobs, locs


# ERP 账号与权限：不是每个员工都有 ERP 账号（装配技工、检验员、实习生、外包没有）
def erp_groups(p):
    d, t, lvl = p["dept"], p["title"], p["level"]
    g = ["base.group_user"]
    if p["employment"] in ("实习", "外包") or t in ("装配技工", "检验员"):
        return None
    if d.startswith("S-") or d == "SALES":
        if d == "SALES" or "区域经理" in t or "部经理" in t or "负责人" in t:
            g += ["sales_team.group_sale_manager"]
        elif d == "S-OPS":
            g += ["sales_team.group_sale_salesman_all_leads", "account.group_account_invoice"]
        else:
            g += ["sales_team.group_sale_salesman"]
        g += ["stock.group_stock_user"] if d == "S-OPS" else []
    if d == "GM":
        g += ["sales_team.group_sale_manager", "purchase.group_purchase_manager", "stock.group_stock_manager",
              "account.group_account_manager", "hr.group_hr_manager", "project.group_project_manager", "mrp.group_mrp_manager"]
    if d == "MKT":
        g += ["sales_team.group_sale_salesman_all_leads"] if lvl.startswith("M") else []
    if d == "SVC":
        g += ["project.group_project_user", "stock.group_stock_user", "sales_team.group_sale_salesman"]
        if lvl.startswith("M"):
            g += ["project.group_project_manager"]
    if d.startswith("RD"):
        g += ["project.group_project_user"] + (["project.group_project_manager", "mrp.group_mrp_user"] if lvl.startswith("M") else [])
    if d == "SCM":
        g += ["purchase.group_purchase_manager", "stock.group_stock_manager", "mrp.group_mrp_manager"]
    if d == "PUR":
        g += ["purchase.group_purchase_manager" if lvl.startswith("M") else "purchase.group_purchase_user", "stock.group_stock_user"]
    if d == "MFG":
        g += ["mrp.group_mrp_manager" if lvl.startswith("M") else "mrp.group_mrp_user", "stock.group_stock_user"]
    if d == "QA":
        g += ["mrp.group_mrp_user", "stock.group_stock_user"]
    if d == "WH":
        g += ["stock.group_stock_manager" if lvl.startswith("M") else "stock.group_stock_user"]
    if d == "FIN":
        g += ["account.group_account_manager" if lvl.startswith("M") else "account.group_account_invoice", "account.group_account_user",
              "sales_team.group_sale_salesman_all_leads", "purchase.group_purchase_user"]
    if d == "HR":
        g += ["hr.group_hr_manager" if lvl.startswith("M") else "hr.group_hr_user", "hr_holidays.group_hr_holidays_manager" if lvl.startswith("M") else "hr_holidays.group_hr_holidays_user"]
    if d == "IT":
        g += ["base.group_system"] if t == "ERP 实施顾问" or lvl.startswith("M") else []
    if lvl.startswith("M") and d != "GM":
        g += ["hr_holidays.group_hr_holidays_responsible", "hr_expense.group_hr_expense_team_approver"]
    return g


def step_people(o, dept_ids, jobs, locs):
    ref_cache = {}

    def gid(x):
        if x not in ref_cache:
            ref_cache[x] = o.ref(x)
        return ref_cache[x]

    emp_ids, user_ids = {}, {}
    for p in D["people"]:
        groups = erp_groups(p)
        uid = None
        if groups:
            uid = o.one("res.users", [("login", "=", p["email"]), ("active", "in", [True, False])])
            if not uid:
                uid = o.create("res.users", {
                    "name": p["name"], "login": p["email"], "email": p["email"], "password": E["EMPLOYEE_PASSWORD"],
                    "lang": "zh_CN", "tz": "Asia/Shanghai", "groups_id": [(6, 0, [gid(g) for g in groups if gid(g)])],
                }, ctx={"no_reset_password": True})
            user_ids[p["no"]] = uid
        emp = o.one("hr.employee", [("barcode", "=", p["no"]), ("active", "in", [True, False])]) or \
            (uid and o.one("hr.employee", [("user_id", "=", uid), ("active", "in", [True, False])]))
        vals = {
            "name": p["name"], "barcode": p["no"], "department_id": dept_ids[p["dept"]], "job_id": jobs[(p["title"], p["dept"])],
            "job_title": p["title"], "work_email": p["email"], "mobile_phone": p["phone"], "work_location_id": locs[p["office"]],
            "gender": p["gender"], "employee_type": {"正式": "employee", "试用": "employee", "实习": "student", "外包": "contractor"}[p["employment"]],
        }
        if uid:
            vals["user_id"] = uid
        if emp:
            o.write("hr.employee", emp, vals)
        else:
            emp = o.create("hr.employee", vals)
        emp_ids[p["no"]] = emp
    for p in D["people"]:
        vals = {}
        if p.get("manager"):
            vals["parent_id"] = emp_ids[p["manager"]]
            vals["coach_id"] = emp_ids[p["manager"]]
        if p.get("note"):
            vals["notes"] = p["note"]
        if vals:
            o.write("hr.employee", emp_ids[p["no"]], vals)
    for code, did in dept_ids.items():
        head = next((p for p in D["people"] if p["dept"] == code and p is next(q for q in D["people"] if q["dept"] == code)), None)
        if head:
            o.write("hr.department", did, {"manager_id": emp_ids[head["no"]]})
    # 已离职：归档员工和 ERP 账号
    reason = o.one("hr.departure.reason", [])
    for p in D["people"]:
        if p["status"] == "left":
            o.write("hr.employee", emp_ids[p["no"]], {"active": False, "departure_date": p["left_date"], "departure_reason_id": reason,
                                                       "departure_description": "个人原因主动离职"})
            if p["no"] in user_ids:
                o.write("res.users", user_ids[p["no"]], {"active": False})
    return emp_ids, user_ids


def step_teams(o, user_ids):
    teams = {}
    names = {"S-EC": "华东销售部", "S-SC": "华南销售部", "S-NC": "华北销售部", "S-SW": "西南销售部", "S-KA": "大客户部", "S-CH": "渠道部"}
    for code, name in names.items():
        members = [user_ids[p["no"]] for p in D["people"] if p["dept"] == code and p["no"] in user_ids and p["status"] == "active"]
        leader = next(p["no"] for p in D["people"] if p["dept"] == code)
        tid = o.one("crm.team", [("name", "=", name)])
        vals = {"name": name, "user_id": user_ids.get(leader), "member_ids": [(6, 0, members)], "use_leads": True, "use_opportunities": True,
                "invoiced_target": {"S-EC": 2600000, "S-SC": 1500000, "S-NC": 1200000, "S-SW": 700000, "S-KA": 3000000, "S-CH": 1600000}[code]}
        teams[code] = o.write("crm.team", tid, vals) and tid if tid else o.create("crm.team", vals)
    for t in o.read("crm.team", [("name", "not in", list(names.values()))], ["id"]):
        o.write("crm.team", t["id"], {"active": False})
    return teams


def step_terms(o):
    terms = {}
    spec = {
        "款到发货": [{"value": "percent", "value_amount": 100, "nb_days": 0}],
        "月结30天": [{"value": "percent", "value_amount": 100, "nb_days": 30, "delay_type": "days_after_end_of_month"}],
        "月结60天": [{"value": "percent", "value_amount": 100, "nb_days": 60, "delay_type": "days_after_end_of_month"}],
        "预付30%尾款发货前结清": [{"value": "percent", "value_amount": 30, "nb_days": 0}, {"value": "percent", "value_amount": 70, "nb_days": 15}],
        "预付50%": [{"value": "percent", "value_amount": 50, "nb_days": 0}, {"value": "percent", "value_amount": 50, "nb_days": 30}],
        "预付30%": [{"value": "percent", "value_amount": 30, "nb_days": 0}, {"value": "percent", "value_amount": 70, "nb_days": 30}],
        "预付": [{"value": "percent", "value_amount": 100, "nb_days": 0}],
        "季付": [{"value": "percent", "value_amount": 100, "nb_days": 15}],
    }
    for name, lines in spec.items():
        terms[name] = o.one("account.payment.term", [("name", "=", name)]) or o.create("account.payment.term", {
            "name": name, "line_ids": [(0, 0, l) for l in lines]})
    return terms


def tag(o, model, name, cache={}):
    k = (model, name)
    if k not in cache:
        cache[k] = o.one(model, [("name", "=", name)]) or o.create(model, {"name": name})
    return cache[k]


def step_partners(o, user_ids, teams, terms):
    cn = o.one("res.country", [("code", "=", "CN")])
    states = {s["name"]: s["id"] for s in o.read("res.country.state", [("country_id", "=", cn)], ["name"])}

    def state(prov):
        return next((v for k, v in states.items() if k.startswith(prov)), False)

    customers = {}
    for c in D["customers"]:
        pid = o.one("res.partner", [("ref", "=", c["id"])])
        team_code = c["region"] if c["tier"] == "C" or c["tier"] == "B" else ("S-KA" if c["tier"] == "KA" else "S-CH")
        owner = PEOPLE[c["owner"]]
        team_code = owner["dept"] if owner["dept"] in teams else team_code
        vals = {
            "name": c["name"], "is_company": True, "ref": c["id"], "city": c["city"], "state_id": state(c["province"]), "country_id": cn,
            "user_id": user_ids.get(c["owner"]), "customer_rank": 1,
            "property_payment_term_id": terms[c["payment_term"]], "credit_limit": c["credit_limit"], "use_partner_credit_limit": bool(c["credit_limit"]),
            "category_id": [(6, 0, [tag(o, "res.partner.category", c["kind"]), tag(o, "res.partner.category", f"{c['tier']}类客户" if c["tier"] in "ABC" else c["tier"])])],
            "comment": f"{c['short']}；{'门店约 ' + str(c['stores']) + ' 家；' if c['stores'] else ''}合作始于 {c['since'][:7]}。",
            "phone": c["contacts"][0]["phone"],
        }
        if pid:
            o.write("res.partner", pid, vals)
        else:
            pid = o.create("res.partner", vals)
            for ct in c["contacts"]:
                o.create("res.partner", {"name": ct["name"], "parent_id": pid, "function": ct["role"], "mobile": ct["phone"], "type": "contact"})
        customers[c["id"]] = pid
    vendors = {}
    for v in D["vendors"]:
        pid = o.one("res.partner", [("ref", "=", v["id"])]) or o.create("res.partner", {
            "name": v["name"], "is_company": True, "ref": v["id"], "city": v["city"], "country_id": cn, "supplier_rank": 1,
            "property_supplier_payment_term_id": terms.get(v["payment_term"]), "comment": f"供应：{v['category']}",
            "category_id": [(6, 0, [tag(o, "res.partner.category", "供应商")])]})
        vendors[v["name"]] = pid
    return customers, vendors


def step_products(o, uoms, vendors):
    cats = {}
    root = o.ref("product.product_category_all")
    for p in D["products"]:
        parent = root
        path = ""
        for part in p["category"].split("/"):
            path = f"{path}/{part}"
            if path not in cats:
                cats[path] = o.one("product.category", [("name", "=", part), ("parent_id", "=", parent)]) or \
                    o.create("product.category", {"name": part, "parent_id": parent})
            parent = cats[path]
        p["categ_id"] = parent
    buy = o.ref("purchase_stock.route_warehouse0_buy")
    mfg = o.ref("mrp.route_warehouse0_manufacture")
    tax6 = o.one("account.tax", [("amount", "=", 6), ("type_tax_use", "=", "sale")])
    tax13 = o.one("account.tax", [("amount", "=", 13), ("type_tax_use", "=", "sale")])
    products = {}
    for p in D["products"]:
        tid = o.one("product.template", [("default_code", "=", p["code"])])
        vals = {
            "name": p["name"], "default_code": p["code"], "list_price": p["price"], "standard_price": p["cost"],
            "type": "service" if p["type"] == "service" else "consu", "is_storable": p["type"] == "product",
            "categ_id": p["categ_id"], "uom_id": uoms[p["uom"]], "uom_po_id": uoms[p["uom"]],
            "sale_ok": p["price"] > 0, "purchase_ok": not p["made"] and p["type"] != "service",
            "invoice_policy": "order" if p["type"] == "service" else "delivery",
            "route_ids": [(6, 0, [mfg] if p["made"] else ([buy] if p["type"] != "service" else []))],
            # 服务按 6% 开票，货物 13%
            "taxes_id": [(6, 0, [tax6 if p["type"] == "service" else tax13])],
        }
        if p["code"] in D["supply"] and not tid:
            vals["seller_ids"] = [(0, 0, {"partner_id": vendors[D["supply"][p["code"]]], "price": p["cost"], "delay": 7 if "进口" not in D["supply"][p["code"]] else 35, "min_qty": 1})]
        if tid:
            o.write("product.template", tid, vals)
        else:
            tid = o.create("product.template", vals)
        products[p["code"]] = o.read("product.product", [("product_tmpl_id", "=", tid)], ["id"])[0]["id"]
    for code, comps in D["boms"].items():
        tmpl = o.read("product.product", [("id", "=", products[code])], ["product_tmpl_id"])[0]["product_tmpl_id"][0]
        if not o.one("mrp.bom", [("product_tmpl_id", "=", tmpl)]):
            o.create("mrp.bom", {"product_tmpl_id": tmpl, "product_qty": 1, "type": "normal", "code": f"BOM-{code}-v3",
                                 "bom_line_ids": [(0, 0, {"product_id": products[c], "product_qty": q}) for c, q in comps]})
    return products


def step_stock(o, products):
    loc = o.read("stock.warehouse", [], ["lot_stock_id"])[0]["lot_stock_id"][0]
    for p in D["products"]:
        if p["type"] != "product":
            continue
        qty = {"整机/半自动": 12, "整机/全自动": 8, "整机/冷萃": 10, "磨豆机": 20, "配套设备": 30, "配件": 120, "备件": 150, "原材料": 220}.get(p["category"], 0)
        if qty and not o.search("stock.quant", [("product_id", "=", products[p["code"]]), ("location_id", "=", loc)]):
            q = o.create("stock.quant", {"product_id": products[p["code"]], "location_id": loc, "inventory_quantity": qty}, ctx={"inventory_mode": True})
            o.call("stock.quant", "action_apply_inventory", [q])
        if p["category"] in ("备件", "原材料") and not o.search("stock.warehouse.orderpoint", [("product_id", "=", products[p["code"]])]):
            o.create("stock.warehouse.orderpoint", {"product_id": products[p["code"]], "location_id": loc, "product_min_qty": 30, "product_max_qty": 200, "trigger": "manual"})


def main():
    steps = sys.argv[1:] or ["company", "modules", "settings", "master"]
    o = admin()
    if "company" in steps:
        step_company(o)
    if "modules" in steps:
        step_modules(o)
        o = admin()
    if "settings" in steps:
        step_settings(o)
    if "master" in steps:
        uoms = step_uom(o)
        dept_ids, jobs, locs = step_hr(o)
        emp_ids, user_ids = step_people(o, dept_ids, jobs, locs)
        print("people", len(emp_ids), "erp users", len(user_ids))
        teams = step_teams(o, user_ids)
        terms = step_terms(o)
        customers, vendors = step_partners(o, user_ids, teams, terms)
        print("partners", len(customers), len(vendors))
        products = step_products(o, uoms, vendors)
        step_stock(o, products)
        save("odoo_ids.json", {"emp": emp_ids, "user": user_ids, "teams": teams, "terms": terms, "customers": customers,
                               "vendors": vendors, "products": products, "depts": dept_ids})
        print("master done")


if __name__ == "__main__":
    main()
