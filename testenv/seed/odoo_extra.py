"""Odoo 其余业务：商机、假期、报销、劳动合同、研发与市场项目、售后工单。

uv run python seed/odoo_extra.py [crm hr contracts projects tickets]
"""

import random
import sys
from datetime import date, datetime, timedelta

from common import company, load, save
from odoo_rpc import Odoo
from people import BY_NO, PEOPLE, staff, who

D = company()
IDS = load("odoo_ids.json")
R = random.Random(23)
TODAY = date.fromisoformat(D["today"])
o = Odoo()


def uid(no):
    return IDS["user"].get(no) if BY_NO[no]["status"] == "active" else None


def emp(no):
    return IDS["emp"][no]


def rnd_day(a: date, b: date):
    return a + timedelta(days=R.randint(0, max(0, (b - a).days)))


# ---------- 商机 ----------
def step_crm():
    stages = o.read("crm.stage", [], ["name", "sequence", "is_won"], order="sequence")
    names = ["新线索", "需求确认", "方案报价", "商务谈判", "赢单"]
    for st, n in zip(stages, ["新线索", "需求确认", "方案报价", "赢单"]):
        o.write("crm.stage", st["id"], {"name": n})
    if not o.one("crm.stage", [("name", "=", "商务谈判")]):
        o.create("crm.stage", {"name": "商务谈判", "sequence": 3})
    stg = {s["name"]: s["id"] for s in o.read("crm.stage", [], ["name"])}
    o.write("crm.stage", stg["赢单"], {"sequence": 10})
    lost = {}
    for n in ["价格高于竞品", "选择了竞品", "客户预算取消", "联系不上", "交期不满足", "客户自己采购二手设备"]:
        lost[n] = o.one("crm.lost.reason", [("name", "=", n)]) or o.create("crm.lost.reason", {"name": n})
    sources = {n: (o.one("utm.source", [("name", "=", n)]) or o.create("utm.source", {"name": n})) for n in ["展会", "官网咨询", "老客户介绍", "经销商转介", "电话开发", "招标网"]}
    reps = [p for p in PEOPLE if p["dept"] in ("S-EC", "S-SC", "S-NC", "S-SW", "S-KA", "S-CH") and "经理" in p["title"]]
    prospects = ["{}{}咖啡".format(c, s) for c in ["苏州", "宁波", "厦门", "长沙", "郑州", "西安", "昆明", "青岛"] for s in ["山茶", "松间", "拾光", "西窗", "半岛"]]
    ids = []
    for i in range(320):
        rep = R.choice(reps)
        start = rnd_day(date(2025, 1, 1), TODAY)
        age = (TODAY - start).days
        existing = R.random() < 0.55
        c = R.choice([c for c in D["customers"] if c["owner"] == rep["no"]] or D["customers"])
        model = R.choice(["S2", "S2 Pro", "A3", "A5", "A5 Lite", "G80", "维保合同"])
        qty = R.randint(1, 30)
        price = {"S2": 23800, "S2 Pro": 32800, "A3": 36000, "A5": 58000, "A5 Lite": 26800, "G80": 6800, "维保合同": 2400}[model]
        vals = {
            "name": f"{c['short'] if existing else R.choice(prospects)} {model} ×{qty}" + R.choice(["", " 新店", " 换机", " 二期", " 试点"]),
            "type": "opportunity", "user_id": uid(rep["no"]), "team_id": IDS["teams"].get(rep["dept"]),
            "expected_revenue": round(price * qty * R.uniform(0.8, 1.0), -2), "source_id": sources[R.choice(list(sources))],
            "date_deadline": (start + timedelta(days=R.randint(20, 120))).isoformat(),
            "description": R.choice(["客户在比较三家，我们价格偏高但售后有优势。", "老板很认可 A 系列的出品稳定性，关键是预算。", "需要先送一台试机两周。", "客户采购走招标，需要准备资质文件。", "门店分布在三个城市，关注上门维修时效。", ""]),
        }
        if existing:
            vals["partner_id"] = IDS["customers"][c["id"]]
        else:
            vals.update(contact_name=R.choice("王李张刘陈杨") + R.choice(["总", "经理", "老板", "店长"]), phone=f"13{R.randint(100000000, 999999999)}")
        if age > 150:
            outcome = R.choices(["won", "lost"], weights=[45, 55])[0]
        elif age > 40:
            outcome = R.choices(["won", "lost", "open"], weights=[30, 30, 40])[0]
        else:
            outcome = "open"
        if outcome == "won":
            vals["stage_id"] = stg["赢单"]
        elif outcome == "open":
            vals["stage_id"] = stg[R.choice(names[:4])]
            vals["probability"] = {stg["新线索"]: 10, stg["需求确认"]: 30, stg["方案报价"]: 50, stg["商务谈判"]: 70}[vals["stage_id"]]
        lid = o.create("crm.lead", vals)
        if outcome == "lost":
            o.write("crm.lead", lid, {"stage_id": stg[R.choice(names[1:4])]})
            o.write("crm.lead", lid, {"active": False, "probability": 0, "lost_reason_id": lost[R.choice(list(lost))]})
        if outcome == "open" and R.random() < 0.8:
            o.create("mail.activity", {
                "res_model_id": o.one("ir.model", [("model", "=", "crm.lead")]), "res_id": lid, "user_id": uid(rep["no"]),
                "activity_type_id": o.ref("mail.mail_activity_data_call") if R.random() < 0.5 else o.ref("mail.mail_activity_data_todo"),
                "summary": R.choice(["回访试机结果", "发送修订报价", "约老板面谈", "确认招标时间", "寄样品", "跟进付款方式"]),
                "date_deadline": rnd_day(TODAY - timedelta(days=20), TODAY + timedelta(days=20)).isoformat(),
            })
        ids.append((lid, start.isoformat()))
    save("crm_dates.json", ids)
    print("crm", len(ids))


# ---------- 假期与报销 ----------
def step_hr():
    types = {}
    spec = [("年假", "yes", "manager", "day"), ("病假", "no", "manager", "half_day"), ("调休", "yes", "manager", "half_day"),
            ("事假", "no", "both", "half_day"), ("婚假", "no", "hr", "day"), ("产假", "no", "hr", "day")]
    existing = o.read("hr.leave.type", [], ["name"], order="id")
    for i, (name, alloc, valid, unit) in enumerate(spec):
        vals = {"name": name, "requires_allocation": alloc, "leave_validation_type": valid, "request_unit": unit}
        if i < len(existing):
            o.write("hr.leave.type", existing[i]["id"], vals)
            types[name] = existing[i]["id"]
        else:
            types[name] = o.create("hr.leave.type", vals)
    active = [p for p in PEOPLE if p["status"] == "active"]
    for year in (2025, 2026):
        for p in active:
            if p["employment"] in ("实习", "外包"):
                continue
            tenure = year - int(p["hire_date"][:4])
            days = 5 + (5 if tenure >= 10 else 0) + min(tenure, 5)  # 法定年假 + 司龄福利假，每满一年加 1 天，最多加 5 天
            a = o.create("hr.leave.allocation", {"name": f"{year} 年年假", "holiday_status_id": types["年假"], "employee_id": emp(p["no"]),
                                                 "number_of_days": days, "date_from": f"{year}-01-01", "date_to": f"{year}-12-31", "allocation_type": "regular"})
            o.call("hr.leave.allocation", "action_approve", [a])
        for p in R.sample(active, 30):
            a = o.create("hr.leave.allocation", {"name": f"{year} 加班调休", "holiday_status_id": types["调休"], "employee_id": emp(p["no"]),
                                                 "number_of_days": R.choice([0.5, 1, 1.5, 2, 3]), "date_from": f"{year}-01-01", "date_to": f"{year}-12-31", "allocation_type": "regular"})
            o.call("hr.leave.allocation", "action_approve", [a])
    n = 0
    for _ in range(650):
        p = R.choice([q for q in active if q["employment"] != "外包"])
        kind = R.choices(["年假", "病假", "事假", "调休", "婚假"], weights=[55, 20, 15, 8, 2])[0]
        start = rnd_day(max(date(2025, 1, 6), date.fromisoformat(p["hire_date"])), TODAY + timedelta(days=30))
        if start.weekday() >= 5:
            continue
        length = {"年假": R.choice([1, 1, 2, 3, 5]), "病假": R.choice([1, 1, 2]), "事假": 1, "调休": 1, "婚假": 10}[kind]
        end = start + timedelta(days=length - 1)
        try:
            lv = o.create("hr.leave", {"holiday_status_id": types[kind], "employee_id": emp(p["no"]), "request_date_from": start.isoformat(),
                                       "request_date_to": end.isoformat(), "name": R.choice(["回老家", "孩子生病", "看病", "办证件", "旅游", "搬家", "", ""])})
        except RuntimeError:
            continue
        if start < TODAY - timedelta(days=3) or R.random() < 0.5:
            try:
                o.call("hr.leave", "action_approve", [lv])
                if kind == "事假":
                    o.call("hr.leave", "action_validate", [lv])
            except RuntimeError:
                pass
        elif R.random() < 0.1:
            o.call("hr.leave", "action_refuse", [lv])
        n += 1
    # 产假
    for p in PEOPLE:
        if p.get("note", "").startswith("产假"):
            if not o.one("hr.leave", [("employee_id", "=", emp(p["no"])), ("holiday_status_id", "=", types["产假"])]):
                lv = o.create("hr.leave", {"holiday_status_id": types["产假"], "employee_id": emp(p["no"]), "request_date_from": "2026-10-08", "request_date_to": "2027-02-05", "name": "产假"})
                o.call("hr.leave", "action_approve", [lv])
    print("leaves", n)


def step_expenses():
    active = [p for p in PEOPLE if p["status"] == "active"]

    cats = {}
    for name, code in [("差旅-交通", "EXP-TRAVEL"), ("差旅-住宿", "EXP-HOTEL"), ("差旅-餐补", "EXP-MEAL"), ("客户招待", "EXP-ENT"), ("市内交通", "EXP-TAXI"), ("办公用品", "EXP-OFFICE"), ("通讯费", "EXP-PHONE")]:
        cats[name] = o.one("product.product", [("default_code", "=", code)]) or o.create("product.product", {
            "name": name, "default_code": code, "can_be_expensed": True, "type": "service", "purchase_ok": True, "sale_ok": False, "standard_price": 0})
    travellers = [p for p in active if p["dept"].startswith(("S-", "SVC", "MKT")) or p["level"] in ("M2", "M3", "M4", "M5")]
    sheets = 0
    for _ in range(420):
        p = R.choice(travellers)
        if p["no"] not in IDS["user"]:
            continue
        d = rnd_day(date(2025, 1, 3), TODAY - timedelta(days=2))
        new_rule = d >= date(2026, 3, 1)
        city = R.choice(["上海", "北京", "深圳", "广州", "杭州", "成都", "南京", "厦门", "西安", "长沙"])
        tier1 = city in ("上海", "北京", "深圳", "广州")
        nights = R.randint(1, 4)
        hotel_cap = (500 if tier1 else 400) if new_rule else (450 if tier1 else 350)
        items = [
            ("差旅-交通", f"高铁 苏州—{city} 往返", R.choice([180, 260, 420, 650, 1120, 1580])),
            ("差旅-住宿", f"{city} 酒店 {nights} 晚", nights * R.choice([hotel_cap - 50, hotel_cap, hotel_cap + 80])),  # 少数超标
            ("市内交通", f"{city} 打车", R.randint(40, 260)),
        ]
        items.append(("差旅-餐补", f"{nights + 1} 天餐补", (nights + 1) * 100) if new_rule else ("客户招待", f"{city} 客户晚餐", R.randint(300, 1800)))
        if R.random() < 0.2:
            items.append(("客户招待", "客户招待", R.randint(400, 3500)))
        lines = [o.create("hr.expense", {"name": t, "employee_id": emp(p["no"]), "product_id": cats[c], "total_amount_currency": a, "date": d.isoformat(),
                                         "payment_mode": "own_account", "description": "出差拜访客户" if p["dept"].startswith("S") else "上门服务"}) for c, t, a in items]
        sheet = o.create("hr.expense.sheet", {"name": f"{d.strftime('%Y-%m')} {city}出差", "employee_id": emp(p["no"]), "expense_line_ids": [(6, 0, lines)]})
        age = (TODAY - d).days
        try:
            o.call("hr.expense.sheet", "action_submit_sheet", [sheet])
            if age > 10 or R.random() < 0.3:
                if R.random() < 0.06:
                    o.call("hr.expense.sheet", "action_refuse_expense_sheets", [sheet], reason="住宿超标准，请补充说明后重新提交")
                else:
                    o.call("hr.expense.sheet", "action_approve_expense_sheets", [sheet])
                    if age > 20:
                        o.call("hr.expense.sheet", "action_sheet_move_post", [sheet])
        except RuntimeError as e:
            print("expense", e)
        sheets += 1
    print("expense sheets", sheets)


# ---------- 劳动合同与工资（敏感） ----------
WAGE = {"P0": (3000, 3500), "P1": (6000, 7800), "P2": (7500, 10500), "P3": (10500, 16500), "P4": (16000, 26000), "P5": (26000, 36000),
        "M1": (15000, 21000), "M2": (21000, 32000), "M3": (32000, 46000), "M4": (46000, 72000), "M5": (95000, 95000)}


def step_contracts():
    for p in PEOPLE:
        if p["employment"] == "外包":
            continue
        lo, hi = WAGE[p["level"]]
        wage = round(R.uniform(lo, hi) * (0.7 if p["dept"].startswith("S-") and p["level"].startswith("P") else 1), -2)
        start = date.fromisoformat(p["hire_date"])
        vals = {"name": f"{p['no']} {p['name']} 劳动合同", "employee_id": emp(p["no"]), "wage": wage, "date_start": max(start, date(2024, 1, 1)).isoformat(),
                "department_id": IDS["depts"][p["dept"]], "state": "open" if p["status"] == "active" else "close",
                "notes": "销售岗另有提成，按《销售提成方案》执行" if p["dept"].startswith("S-") else ""}
        if p["employment"] == "实习":
            vals["date_end"] = "2027-01-15"
        if p["employment"] == "试用":
            vals["trial_date_end"] = "2027-03-13"
        if p["status"] == "left":
            vals["date_end"] = p["left_date"]
        if not o.one("hr.contract", [("employee_id", "=", emp(p["no"]))]):
            o.create("hr.contract", vals)
    print("contracts done")


# ---------- 项目 ----------
def stages_for(project, names):
    out = {}
    for i, n in enumerate(names):
        out[n] = o.create("project.task.type", {"name": n, "sequence": i, "project_ids": [(4, project)], "fold": n in ("已完成", "已关闭", "取消")})
    return out


def task_tags(names):
    return {n: (o.one("project.tags", [("name", "=", n)]) or o.create("project.tags", {"name": n})) for n in names}


def step_projects():
    def project(name, mgr_spec, desc):
        return o.create("project.project", {"name": name, "user_id": uid(who(mgr_spec)["no"]), "description": desc, "privacy_visibility": "employees"})

    a7 = project("QX-A7 新一代全自动开发", "RD-PM:产品总监", "目标售价 42,800，目标 BOM 成本 21,000。EVT 2026-09-15 / DVT 2026-11-20 / PVT 2027-01-20 / 上市 2027-03。")
    st = stages_for(a7, ["待办", "进行中", "评审中", "已完成", "取消"])
    tasks = [
        ("PRD v1.0 定稿", "RD-PM:产品总监", "已完成", "2026-06-10"), ("冲泡单元结构设计", "RD-HW:结构工程师#0", "已完成", "2026-08-01"),
        ("双锅炉温控板原理图", "RD-HW:电子工程师#0", "已完成", "2026-07-20"), ("EVT 样机 10 台装配", "RD-HW:硬件经理", "已完成", "2026-09-15"),
        ("EVT 测试与报告", "RD-QA:测试经理", "已完成", "2026-09-26"), ("冲泡单元卡滞问题（高温脂）", "RD-HW:结构工程师#1", "进行中", "2026-12-20"),
        ("蒸汽棒出汽稳定性", "RD-HW:热力学工程师", "已完成", "2026-11-10"), ("BOM 降本到 21,000 以内", "PUR:采购工程师#0", "进行中", "2026-12-31"),
        ("EMC 认证送测", "RD-HW:电子工程师#1", "待办", "2026-12-22"), ("固件 5.0：双锅炉独立温控", "RD-FW:嵌入式工程师#0", "进行中", "2027-01-10"),
        ("IoT 远程诊断适配 A7", "RD-CLOUD:后端工程师#0", "进行中", "2027-01-15"), ("DVT 可靠性测试（10 万次）", "RD-QA:测试工程师#0", "进行中", "2027-01-05"),
        ("PVT 小批 50 台", "MFG:生产经理", "待办", "2027-02-03"), ("上市发布会方案", "MKT:市场总监", "进行中", "2027-02-15"),
        ("售后培训教材", "SVC:售后服务经理", "待办", "2027-02-28"), ("包装设计与跌落测试", "RD-HW:结构工程师#2", "评审中", "2026-12-25"),
    ]
    for name, spec, stage, dl in tasks:
        o.create("project.task", {"name": name, "project_id": a7, "user_ids": [(6, 0, [u for u in [uid(who(spec)["no"])] if u])], "stage_id": st[stage], "date_deadline": dl})
    fw = project("固件 4.1", "RD-FW:嵌入式软件经理", "A 系列固件 4.1：远程诊断上报优化、清洗提醒、英文界面。计划 2027-01 发布。")
    st = stages_for(fw, ["待办", "进行中", "测试中", "已完成"])
    for i, name in enumerate(["故障码上报去重", "清洗提醒按出杯量触发", "英文界面", "OTA 断点续传", "E12 水泵过流保护阈值", "日志压缩上传", "低温环境预热策略"]):
        o.create("project.task", {"name": name, "project_id": fw, "user_ids": [(6, 0, [uid(staff("RD-FW")[i % 6]["no"])])], "stage_id": st[R.choice(list(st))]})
    mk = project("2027 春季新品发布会", "MKT:市场总监", "A7 上市发布会，2027-03-18，上海。")
    st = stages_for(mk, ["待办", "进行中", "已完成"])
    for name in ["场地预订", "邀约 50 家大客户", "发布会视频拍摄", "媒体与公众号预热", "伴手礼", "现场咖啡师"]:
        o.create("project.task", {"name": name, "project_id": mk, "user_ids": [(6, 0, [uid(R.choice(staff("MKT"))["no"])])], "stage_id": st[R.choice(list(st))]})
    print("projects done")


SYMPTOMS = {
    "E07 流量异常": ["早上开机报 E07", "出水时报 E07，重启后正常", "E07 频繁报警，无法出杯"],
    "漏水": ["机器底部有积水", "冲煮头漏水", "蒸汽棒关不严，一直滴水"],
    "不加热": ["开机 30 分钟锅炉温度不上升", "咖啡温度偏低，只有 70 度左右", "报 E03 加热超时"],
    "磨豆异常": ["磨豆时异响", "出粉量不稳定", "磨豆机不启动"],
    "奶系统": ["奶系统漏奶", "奶泡太稀", "奶管堵塞，清洗后仍不出奶"],
    "触摸屏": ["触摸屏无响应", "屏幕花屏", "屏幕偶尔黑屏"],
    "水泵": ["水泵噪音大", "报 E12 水泵过流", "出水压力不足，萃取很慢"],
    "定期保养": ["年度保养", "更换密封圈与分水网", "季度除垢"],
    "安装调试": ["新机安装调试", "门店搬迁移机", "新店安装 + 培训"],
}
RESULTS = ["已更换流量计并升级固件，测试 20 杯正常", "更换冲煮头密封圈，正常", "加热管烧坏，已更换 1600W 加热管", "清洗奶系统，更换奶管，正常",
           "主控板损坏，已申请备件，下周二再上门", "客户操作问题，已重新培训", "水泵老化，更换振动泵", "已完成保养，建议客户使用净水器",
           "远程升级固件后恢复", "现场未复现，留观一周"]


def step_tickets():
    proj = o.create("project.project", {"name": "售后服务工单", "user_id": uid(who("SVC:售后服务经理")["no"]), "privacy_visibility": "employees",
                                        "description": "客户报修、保养、安装。响应时限：省会城市 24 小时，其他 48 小时。"})
    st = stages_for(proj, ["待受理", "已派工", "处理中", "待备件", "已完成", "已关闭"])
    tags = task_tags(list(SYMPTOMS) + ["保内", "保外", "维保合同", "外包工程师"])
    engineers = staff("SVC", "售后工程师", active_only=False)
    dispatchers = staff("SVC", "客服")
    machines_by_customer = {}
    for so in o.read("sale.order", [("state", "=", "sale")], ["partner_id", "date_order", "order_line"]):
        machines_by_customer.setdefault(so["partner_id"][1], []).append(so["date_order"][:10])
    cust = [c for c in D["customers"] if c["name"] in machines_by_customer]
    out = []
    serial = 1
    for _ in range(950):
        c = R.choice(cust)
        sold = min(machines_by_customer[c["name"]])
        created = rnd_day(max(date.fromisoformat(sold) + timedelta(days=3), date(2025, 1, 3)), TODAY)
        model = R.choice(["S1", "S2", "S2 Pro", "A3", "A5", "A5 Lite", "G60", "G80"])
        kind = R.choices(list(SYMPTOMS), weights=[8, 14, 10, 8, 8, 5, 8, 20, 12])[0]
        if date(2025, 3, 15) <= created <= date(2025, 4, 30) and model in ("A3", "A5") and R.random() < 0.6:
            kind = "E07 流量异常"
        if date(2025, 6, 1) <= created <= date(2025, 7, 10) and R.random() < 0.3:
            model, kind = "A5", "奶系统"
        local = [e for e in engineers if e["status"] == "active" or date.fromisoformat(e.get("left_date", "2099-01-01")) > created]
        eng = R.choice(local)
        age = (TODAY - created).days
        stage = "已关闭" if age > 20 else R.choice(["待受理", "已派工", "处理中", "待备件", "已完成"]) if age < 6 else R.choice(["已完成", "已关闭", "待备件"])
        prio = "紧急" if R.random() < 0.15 else "一般"
        sn = f"QX{model.replace(' ', '')}-{created.strftime('%y%m')}{serial:04d}"
        serial += 1
        symptom = R.choice(SYMPTOMS[kind])
        ttags = [tags[kind], tags["保内" if age < 365 and R.random() < 0.7 else "保外"]]
        if eng["employment"] == "外包":
            ttags.append(tags["外包工程师"])
        assignee = uid(eng["no"]) or uid(who("SVC:客服主管")["no"])
        result = R.choice(RESULTS) if stage in ("已完成", "已关闭") else None
        tid = o.create("project.task", {
            "name": f"{c['short']} {model} {symptom}", "project_id": proj, "partner_id": IDS["customers"][c["id"]],
            "user_ids": [(6, 0, [assignee])] if stage != "待受理" else [], "stage_id": st[stage], "priority": "1" if prio == "紧急" else "0",
            "tag_ids": [(6, 0, ttags)], "date_deadline": (created + timedelta(days=1 if prio == "紧急" else 2)).isoformat(),
            "description": f"<p>机身号：{sn}</p><p>地址：{c['province']}{c['city']}</p><p>联系人：{c['contacts'][0]['name']} {c['contacts'][0]['phone']}</p><p>故障描述：{symptom}</p>"
                           + (f"<p>处理结果：{result}</p>" if result else "") + (f"<p>外包工程师：{eng['name']}</p>" if eng["employment"] == "外包" else ""),
        })
        out.append({"id": tid, "created": f"{created.isoformat()}T{R.randint(8, 19):02d}:{R.randint(0, 59):02d}", "customer": c["short"], "model": model, "serial": sn,
                    "symptom": symptom, "priority": prio, "engineer": eng["login"] if stage != "待受理" and eng["status"] == "active" else None,
                    "dispatcher": R.choice(dispatchers)["login"], "result": result, "stage": stage})
    save("tickets.json", out)
    print("tickets", len(out))


if __name__ == "__main__":
    for s in sys.argv[1:] or ["crm", "hr", "contracts", "projects", "tickets"]:
        globals()[f"step_{s}"]()
