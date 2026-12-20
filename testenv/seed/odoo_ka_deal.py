"""大事线里的便利店大单：2025-10 中标一期 120 台 A5 Lite，分三批交付（11 月 30 台、12 月 50 台、2026-01 40 台），折扣 21%，含三年标准维保。"""

from datetime import date

from mm_posts import cust
from odoo_flow import IDS, D, o, sale

short = cust("便利店#0")
c = next(c for c in D["customers"] if c["short"] == short)
note = "一期中标合同（招标编号见投标资料），折扣经总经理审批 21%；付款：30% 预付 + 到货验收 60% + 质保金 10%"
for when, qty, stage in [(date(2025, 11, 20), 30, "paid"), (date(2025, 12, 18), 50, "paid"), (date(2026, 1, 15), 40, "invoiced")]:
    lines = [("QX-A5L", qty, 21), ("SV-INSTALL", qty, 0), ("SV-CARE-STD", qty * 3, 21)]
    so = sale(IDS["customers"][c["id"]], c["owner"], lines, when, stage=stage, note=note, ref=f"ZB-{short[:2]}-2025-01-{qty}", pay_ratio=0.9 if stage == "paid" else 1.0, pay_delay=40)
    print(o.read("sale.order", [("id", "=", so)], ["name", "amount_total", "state"]))
