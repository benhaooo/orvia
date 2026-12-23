"""把 Odoo 单据的创建时间和动态（chatter）时间改回业务日期。接口建单时它们都是当天，问「上个月新建了哪些商机」之类会失真。

uv run python seed/odoo_dates.py   （在 ERP 流水、商机、工单都生成之后运行）
"""

import subprocess

from common import ROOT, load

SQL = [
    "update sale_order set create_date = date_order, write_date = greatest(date_order, coalesce(commitment_date, date_order))",
    "update purchase_order set create_date = date_order, write_date = coalesce(date_approve, date_order)",
    "update account_move set create_date = (coalesce(invoice_date, date)::timestamp + time '10:00'), write_date = (coalesce(invoice_date, date)::timestamp + time '10:00')",
    "update account_payment p set create_date = (m.date::timestamp + time '15:00') from account_move m where p.move_id = m.id",
    "update mrp_production set create_date = date_start, write_date = coalesce(date_finished, date_start)",
    "update stock_picking set create_date = scheduled_date, write_date = coalesce(date_done, scheduled_date)",
    "update stock_move set create_date = date",
    "update hr_leave set create_date = (request_date_from - interval '3 days')::timestamp + time '09:30', write_date = request_date_from::timestamp",
    "update hr_expense set create_date = date::timestamp + time '20:00', write_date = date::timestamp + time '20:00'",
    "update hr_expense_sheet s set create_date = sub.d, write_date = sub.d from (select sheet_id, max(create_date) d from hr_expense group by sheet_id) sub where sub.sheet_id = s.id",
    # 试用期新人 12-14 入职，接手了秦燕的部分客户；之前的单据销售员还是秦燕
    "create temp table newbie as select (select id from res_users where login = 'suyutong@qingxiu.example') n, (select id from res_users where login = 'qinyan@qingxiu.example') q",
    "update sale_order set user_id = (select q from newbie) where user_id = (select n from newbie) and date_order < '2026-12-14'",
    "update account_move set invoice_user_id = (select q from newbie) where invoice_user_id = (select n from newbie) and invoice_date < '2026-12-14'",
    "update crm_lead set user_id = (select q from newbie) where user_id = (select n from newbie) and create_date < '2026-12-14'",
]

# 动态里的「已创建」「状态变更」消息跟随单据时间
CHATTER = {"sale.order": "sale_order", "purchase.order": "purchase_order", "account.move": "account_move", "mrp.production": "mrp_production",
           "stock.picking": "stock_picking", "crm.lead": "crm_lead", "project.task": "project_task", "hr.leave": "hr_leave", "hr.expense.sheet": "hr_expense_sheet"}


def main():
    sql = list(SQL)
    vals = ",".join(f"({lid}, '{d} 10:00')" for lid, d in load("crm_dates.json"))
    sql.append(f"update crm_lead l set create_date = v.d::timestamp, date_open = v.d::timestamp, write_date = v.d::timestamp from (values {vals}) v(id, d) where l.id = v.id")
    vals = ",".join(f"({t['id']}, '{t['created'].replace('T', ' ')}')" for t in load("tickets.json"))
    sql.append(f"update project_task t set create_date = v.d::timestamp, write_date = v.d::timestamp, date_assign = v.d::timestamp from (values {vals}) v(id, d) where t.id = v.id")
    for model, table in CHATTER.items():
        sql.append(f"update mail_message m set date = r.create_date + (m.id % 600) * interval '1 second', create_date = r.create_date from {table} r "
                   f"where m.model = '{model}' and m.res_id = r.id")
        sql.append(f"update mail_tracking_value v set create_date = m.date from mail_message m where v.mail_message_id = m.id and m.model = '{model}'")
    script = "begin;\n" + ";\n".join(sql) + ";\ncommit;\n"
    r = subprocess.run(["sudo", "docker", "compose", "exec", "-T", "pg", "psql", "-U", "postgres", "-d", "qingxiu", "-v", "ON_ERROR_STOP=1"],
                       cwd=ROOT, input=script, capture_output=True, text=True)
    print(r.stdout[-800:], r.stderr[-800:])


if __name__ == "__main__":
    main()
