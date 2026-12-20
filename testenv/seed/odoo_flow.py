"""Odoo 业务流水：2025-01 至今按月模拟采购、生产、销售、发货、开票、回款，以及商机。

uv run python seed/odoo_flow.py [probe|run]
"""

import random
import sys
from collections import defaultdict
from datetime import date, datetime, timedelta

from common import OUT, company, load, save
from odoo_rpc import Odoo

D = company()
IDS = load("odoo_ids.json")
R = random.Random(7)
TODAY = date.fromisoformat(D["today"])
PEOPLE = {p["no"]: p for p in D["people"]}
PROD = {p["code"]: p for p in D["products"]}
o = Odoo()

BANK = None


def ts(d: date, hour=None):
    return datetime(d.year, d.month, d.day, hour if hour is not None else R.randint(9, 18), R.randint(0, 59)).strftime("%Y-%m-%d %H:%M:%S")


def bank():
    global BANK
    if BANK is None:
        BANK = o.one("account.journal", [("type", "=", "bank")])
    return BANK


def force_validate(picking_ids, when: date):
    for pk in picking_ids:
        st = o.read("stock.picking", [("id", "=", pk)], ["state", "move_ids"])[0]
        if st["state"] in ("done", "cancel"):
            continue
        o.call("stock.picking", "action_assign", [pk])
        for m in o.read("stock.move", [("picking_id", "=", pk)], ["product_uom_qty", "quantity"]):
            if m["quantity"] < m["product_uom_qty"]:
                o.write("stock.move", m["id"], {"quantity": m["product_uom_qty"]})
        o.write("stock.move", o.search("stock.move", [("picking_id", "=", pk)]), {"picked": True})
        res = o.call("stock.picking", "button_validate", [pk], ctx={"skip_backorder": True, "skip_sms": True, "skip_immediate": True})
        if isinstance(res, dict) and res.get("res_model"):
            raise RuntimeError(f"picking {pk} wants wizard {res['res_model']}")
        o.write("stock.picking", pk, {"date_done": ts(when)})
        o.write("stock.move", o.search("stock.move", [("picking_id", "=", pk)]), {"date": ts(when)})


def pay(move_id, when: date, amount=None):
    ctx = {"active_model": "account.move", "active_ids": [move_id]}
    vals = {"payment_date": when.isoformat(), "journal_id": bank()}
    if amount:
        vals["amount"] = amount
    w = o.create("account.payment.register", vals, ctx=ctx)
    o.call("account.payment.register", "action_create_payments", [w], ctx=ctx)


def post_invoice(inv, when: date, ref=None):
    vals = {"invoice_date": when.isoformat(), "date": when.isoformat()}
    if ref:
        vals["ref"] = ref
    o.write("account.move", inv, vals)
    o.call("account.move", "action_post", [inv])


def sale(partner, owner_no, lines, when: date, *, stage, note=None, ref=None, opp=None, pay_ratio=1.0, pay_delay=None):
    """stage：quote 报价中 / sent 已发报价 / cancel 已取消 / confirmed 已确认未发货 / delivered 已发货未开票 / invoiced 已开票未回款 / paid 已回款"""
    uid = IDS["user"].get(owner_no)
    team = IDS["teams"].get(PEOPLE[owner_no]["dept"]) if owner_no in PEOPLE else None
    vals = {
        "partner_id": partner, "user_id": uid, "date_order": ts(when), "validity_date": (when + timedelta(days=15)).isoformat(),
        "order_line": [(0, 0, {"product_id": IDS["products"][c], "product_uom_qty": q, "price_unit": PROD[c]["price"], "discount": d}) for c, q, d in lines],
    }
    if team:
        vals["team_id"] = team
    if note:
        vals["note"] = note
    if ref:
        vals["client_order_ref"] = ref
    if opp:
        vals["opportunity_id"] = opp
    so = o.create("sale.order", vals, ctx={"mail_create_nosubscribe": True})
    if stage == "quote":
        return so
    if stage == "sent":
        o.write("sale.order", so, {"state": "sent"})
        return so
    if stage == "cancel":
        o.call("sale.order", "action_cancel", [so], ctx={"disable_cancel_warning": True})
        return so
    o.call("sale.order", "action_confirm", [so])
    o.write("sale.order", so, {"date_order": ts(when), "commitment_date": ts(when + timedelta(days=R.randint(3, 20)))})
    if stage == "confirmed":
        return so
    ship = when + timedelta(days=R.randint(1, 12))
    ship = min(ship, TODAY)
    picks = o.search("stock.picking", [("sale_id", "=", so)])
    force_validate(picks, ship)
    if stage == "delivered":
        return so
    ctx = {"active_model": "sale.order", "active_ids": [so], "active_id": so}
    w = o.create("sale.advance.payment.inv", {"advance_payment_method": "delivered"}, ctx=ctx)
    o.call("sale.advance.payment.inv", "create_invoices", [w], ctx=ctx)
    inv_ids = o.read("sale.order", [("id", "=", so)], ["invoice_ids"])[0]["invoice_ids"]
    inv_date = min(ship + timedelta(days=R.randint(0, 5)), TODAY)
    for inv in inv_ids:
        post_invoice(inv, inv_date)
        if stage == "paid":
            pdate = min(inv_date + timedelta(days=pay_delay if pay_delay is not None else R.randint(0, 45)), TODAY)
            total = o.read("account.move", [("id", "=", inv)], ["amount_total"])[0]["amount_total"]
            pay(inv, pdate, None if pay_ratio >= 1 else round(total * pay_ratio, 2))
    return so


def purchase(vendor, buyer_no, lines, when: date, *, stage):
    """stage：draft 询价 / ordered 已下单未到货 / received 已到货未收票 / billed 已收票未付款 / paid 已付款"""
    po = o.create("purchase.order", {
        "partner_id": vendor, "user_id": IDS["user"].get(buyer_no), "date_order": ts(when),
        "order_line": [(0, 0, {"product_id": IDS["products"][c], "product_qty": q, "price_unit": PROD[c]["cost"], "date_planned": ts(when + timedelta(days=7))}) for c, q in lines],
    })
    if stage == "draft":
        return po
    o.call("purchase.order", "button_confirm", [po])
    o.write("purchase.order", po, {"date_approve": ts(when)})
    if stage == "ordered":
        return po
    recv = min(when + timedelta(days=R.randint(3, 15)), TODAY)
    force_validate(o.search("stock.picking", [("purchase_id", "=", po)]), recv)
    if stage == "received":
        return po
    o.call("purchase.order", "action_create_invoice", [po])
    for inv in o.read("purchase.order", [("id", "=", po)], ["invoice_ids"])[0]["invoice_ids"]:
        bill_date = min(recv + timedelta(days=R.randint(0, 10)), TODAY)
        post_invoice(inv, bill_date, ref=f"FP{R.randint(10000000, 99999999)}")
        if stage == "paid":
            pay(inv, min(bill_date + timedelta(days=R.randint(15, 65)), TODAY))
    return po


def manufacture(code, qty, when: date, *, done=True):
    bom = o.one("mrp.bom", [("product_tmpl_id.default_code", "=", code)])
    mo = o.create("mrp.production", {"product_id": IDS["products"][code], "product_qty": qty, "bom_id": bom, "date_start": ts(when, 8),
                                      "user_id": IDS["user"].get(next(p["no"] for p in D["people"] if p["title"] == "计划员"))})
    o.call("mrp.production", "action_confirm", [mo])
    if not done:
        return mo
    o.write("mrp.production", mo, {"qty_producing": qty})
    for m in o.read("stock.move", [("raw_material_production_id", "=", mo)], ["product_uom_qty"]):
        o.write("stock.move", m["id"], {"quantity": m["product_uom_qty"], "picked": True})
    res = o.call("mrp.production", "button_mark_done", [mo], ctx={"skip_consumption": True, "skip_backorder": True})
    if isinstance(res, dict) and res.get("res_model"):
        raise RuntimeError(f"mo {mo} wants wizard {res['res_model']}")
    finish = when + timedelta(days=R.randint(1, 4))
    o.write("mrp.production", mo, {"date_finished": ts(min(finish, TODAY), 17)})
    return mo


def probe():
    cust = IDS["customers"]["C0002"]
    owner = next(c["owner"] for c in D["customers"] if c["id"] == "C0002")
    so = sale(cust, owner, [("QX-A3", 1, 0), ("SV-INSTALL", 1, 0)], date(2025, 1, 6), stage="paid")
    print("so", o.read("sale.order", [("id", "=", so)], ["name", "state", "invoice_status", "amount_total", "date_order"]))
    po = purchase(IDS["vendors"][D["supply"]["SP-PUMP-ULKA"]], next(p["no"] for p in D["people"] if p["dept"] == "PUR"), [("SP-PUMP-ULKA", 50)], date(2025, 1, 3), stage="paid")
    print("po", o.read("purchase.order", [("id", "=", po)], ["name", "state", "invoice_status", "amount_total"]))
    mo = manufacture("QX-S1", 5, date(2025, 1, 4))
    print("mo", o.read("mrp.production", [("id", "=", mo)], ["name", "state", "date_finished"]))


SEASON = {1: 1.25, 2: 0.45, 3: 0.9, 4: 1.0, 5: 1.1, 6: 1.0, 7: 0.85, 8: 0.9, 9: 1.2, 10: 1.0, 11: 1.15, 12: 1.3}
FREQ = {"经销商": 0.38, "连锁咖啡": 0.2, "便利店": 0.1, "烘焙连锁": 0.09, "酒店": 0.05, "写字楼/企业食堂": 0.05, "高校": 0.03, "精品咖啡馆": 0.03}
DISC = {"C": (0, 5), "B": (0, 8), "KA": (8, 18), "渠道": (15, 25)}
# 长期拖款的客户：回款慢、常有部分回款
SLOW = set(R.sample([c["id"] for c in D["customers"] if c["payment_term"] != "款到发货"], 9))
NOTES = ["请在送货前一天电话联系店长", "门店装修中，延后一周送货", "需开具增值税专用发票", "发票抬头与合同主体不一致，已和财务确认",
         "客户要求随机附赠清洁片 2 盒（已申请）", "老客户复购，价格按去年框架协议", "新店开业，需安装后当天培训", "分两批送达：先送上海门店，再送杭州门店"]


def lines_for(c):
    k, n = c["kind"], c.get("stores") or 1
    lo, hi = DISC[c["tier"]]
    d = lambda: round(R.uniform(lo, hi)) if hi else 0
    L = []
    if k == "连锁咖啡":
        m = R.choice(["QX-S2", "QX-S2P", "QX-A5"]); q = R.randint(2, min(20, max(2, n // 6)))
        L += [(m, q, d()), ("QX-G80", q, d()), ("SV-INSTALL", q, 0)]
        if R.random() < 0.5: L.append((R.choice(["SV-CARE-STD", "SV-CARE-PRO"]), q, d()))
        if R.random() < 0.4: L.append(("SV-TRAIN", R.randint(1, 3), 0))
    elif k == "精品咖啡馆":
        L += [(R.choice(["QX-S1", "QX-S2", "QX-S2P"]), 1, d()), (R.choice(["QX-G60", "QX-G80"]), 1, d()), ("AC-PITCHER-600", 2, 0), ("SV-INSTALL", 1, 0)]
    elif k == "酒店":
        q = R.randint(1, 6); L += [(R.choice(["QX-A3", "QX-A5"]), q, d()), ("QX-W2", q, d()), ("SV-CARE-STD", q, d())]
    elif k == "烘焙连锁":
        q = R.randint(2, 10); L += [("QX-A3", q, d()), ("SV-INSTALL", q, 0)]
    elif k == "写字楼/企业食堂":
        q = R.randint(1, 8); L += [(R.choice(["QX-A5L", "QX-A3"]), q, d()), ("SV-CARE-STD", q, d())]
    elif k == "高校":
        q = R.randint(2, 6); L += [("QX-A3", q, d()), ("QX-C1", R.randint(1, 2), d())]
    elif k == "便利店":
        q = R.randint(20, 120); L += [("QX-A5L", q, d()), ("SV-INSTALL", q, 0), ("CS-MILKCLEAN", q * 2, d())]
    elif k == "经销商":
        for code in R.sample(["QX-S1", "QX-S2", "QX-A3", "QX-G60", "QX-G80", "QX-C1"], R.randint(1, 3)):
            L.append((code, R.randint(2, 12), d()))
        for code in R.sample([p["code"] for p in D["products"] if p["category"] in ("配件", "备件", "耗材")], R.randint(2, 6)):
            L.append((code, R.randint(10, 120), d()))
    if R.random() < 0.15 and k not in ("经销商",):
        L.append((R.choice(["CS-DESCALER", "CS-TABLET-100"]), R.randint(2, 20), 0))
    return L


def pay_delay(c):
    base = {"款到发货": (0, 2), "月结30天": (25, 55), "月结60天": (55, 95), "预付30%尾款发货前结清": (0, 10)}[c["payment_term"]]
    dly = R.randint(*base)
    return dly + R.randint(60, 200) if c["id"] in SLOW and R.random() < 0.6 else dly


def month_iter():
    m = date(2025, 1, 1)
    while m <= TODAY:
        yield m
        m = date(m.year + (m.month == 12), m.month % 12 + 1, 1)


def run():
    state = load("flow_state.json") if (OUT / "flow_state.json").exists() else {"done": []}
    buyers = [p["no"] for p in D["people"] if p["dept"] == "PUR" and p["status"] == "active"]
    parts_rep = next(p["no"] for p in D["people"] if p["title"] == "备件专员")
    for m in month_iter():
        key = m.isoformat()[:7]
        if key in state["done"]:
            continue
        growth = 1.0 if m.year == 2025 else 1.15
        last_day = min((date(m.year + (m.month == 12), m.month % 12 + 1, 1) - timedelta(days=1)), TODAY)
        days = (last_day - m).days + 1
        plan = []
        for c in D["customers"]:
            if c["since"][:7] > key:
                continue
            if R.random() < FREQ[c["kind"]] * SEASON[m.month] * growth * days / 30:
                plan.append((c, lines_for(c), m + timedelta(days=R.randint(0, days - 1))))
        # 售后备件零单
        for _ in range(R.randint(6, 14)):
            c = R.choice(D["customers"])
            plan.append(({**c, "owner": parts_rep}, [(R.choice([p["code"] for p in D["products"] if p["category"] == "备件"]), R.randint(1, 4), 0), ("SV-REPAIR", R.randint(1, 3), 0)],
                         m + timedelta(days=R.randint(0, days - 1))))
        # 月初按计划排产
        need = defaultdict(int)
        for _, L, _ in plan:
            for code, q, _ in L:
                if PROD[code]["made"]:
                    need[code] += q
        for code, q in need.items():
            avail = o.read("product.product", [("id", "=", IDS["products"][code])], ["qty_available"])[0]["qty_available"]
            make = max(0, q - avail + R.randint(2, 8))
            if make:
                start = m + timedelta(days=R.randint(0, 4))
                manufacture(code, make, start, done=not (key == TODAY.isoformat()[:7] and R.random() < 0.5))
        # 补采购：低于 40 的外购件补到 200 左右，按供应商合并
        by_vendor = defaultdict(list)
        for code, vendor in D["supply"].items():
            avail = o.read("product.product", [("id", "=", IDS["products"][code])], ["qty_available"])[0]["qty_available"]
            if avail < 40:
                by_vendor[vendor].append((code, int(200 - avail) // 10 * 10 + 10))
        for vendor, L in by_vendor.items():
            when = m + timedelta(days=R.randint(0, 6))
            age = (TODAY - when).days
            stage = "paid" if age > 75 else R.choice(["billed", "received", "paid"]) if age > 20 else R.choice(["ordered", "received"])
            purchase(IDS["vendors"][vendor], R.choice(buyers), L, when, stage=stage)
        # 销售
        for c, L, when in sorted(plan, key=lambda x: x[2]):
            age = (TODAY - when).days
            if R.random() < 0.05:
                stage = "cancel"
            elif age < 4:
                stage = R.choice(["confirmed", "confirmed", "sent"])
            elif age < 12:
                stage = R.choice(["confirmed", "delivered", "delivered"])
            else:
                dly = pay_delay(c)
                stage = "paid" if age - 8 > dly else "invoiced"
            ratio = R.choice([0.3, 0.5, 0.7]) if c["id"] in SLOW and stage == "paid" and R.random() < 0.3 else 1.0
            note = R.choice(NOTES) if R.random() < 0.2 else None
            ref = f"PO-{c['short'][:2]}-{when.strftime('%y%m')}{R.randint(10, 99)}" if c["tier"] in ("KA", "渠道") else None
            try:
                sale(IDS["customers"][c["id"]], c["owner"], L, when, stage=stage, note=note, ref=ref, pay_ratio=ratio,
                     pay_delay=dly if stage == "paid" else None)
            except RuntimeError as e:
                print("sale failed", c["id"], e)
        state["done"].append(key)
        save("flow_state.json", state)
        print(key, "orders", len(plan), "mos", len(need), "pos", len(by_vendor), flush=True)
    # 最近 30 天的待跟进报价
    for _ in range(30):
        c = R.choice(D["customers"])
        sale(IDS["customers"][c["id"]], c["owner"], lines_for(c), TODAY - timedelta(days=R.randint(0, 30)), stage=R.choice(["quote", "sent", "sent"]))
    print("flow done")


if __name__ == "__main__":
    {"probe": probe, "run": run}[sys.argv[1] if len(sys.argv) > 1 else "probe"]()
