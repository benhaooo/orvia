"""IM 聊天记录：大事线（stories.py）+ 由 ERP 单据和售后工单生成的日常沟通 + 闲聊和行政事务。"""

import random
import re
from collections import defaultdict
from datetime import date, datetime, timedelta

from common import OUT, company, load
from mattermost import CHANNELS, TEAM, ms
from odoo_rpc import Odoo
from people import BY_LOGIN, PEOPLE, staff, who
from stories import THREADS

D = company()
R = random.Random(11)
TODAY = date.fromisoformat(D["today"])
CUST = D["customers"]
REGION_CH = {"S-EC": "sales-east", "S-SC": "sales-south", "S-NC": "sales-north", "S-SW": "sales-southwest", "S-KA": "sales-ka", "S-CH": "sales-channel"}
MEMBERS = {name: {p["login"] for p in PEOPLE if f(p)} for name, _, _, _, f in CHANNELS}
BY_NO = {p["no"]: p for p in PEOPLE}


def cust(spec):
    kind, _, idx = spec.partition("#")
    pool = [c for c in CUST if c["kind"] == kind]
    pool.sort(key=lambda c: (c["tier"] != "KA", c["id"]))
    return pool[int(idx or 0) % len(pool)]["short"]


def fill(text):
    text = re.sub(r"\{@([^}]+)\}", lambda m: "@" + who(m.group(1))["login"], text)
    text = re.sub(r"\{cust:([^}]+)\}", lambda m: cust(m.group(1)), text)
    return re.sub(r"\{([^{}]*:[^{}]*)\}", lambda m: who(m.group(1))["name"], text)


def alive(login, when: datetime):
    p = BY_LOGIN[login]
    if p["status"] == "left" and when.date() >= date.fromisoformat(p["left_date"]):
        return False
    return when.date() >= date.fromisoformat(p["hire_date"])


class Out:
    def __init__(self):
        self.lines = []
        self.used = set()

    def ts(self, dt):
        t = ms(dt)
        while t in self.used:
            t += 1
        self.used.add(t)
        return t

    def thread(self, channel, posts, start: datetime):
        """posts: [(login, text, minutes)]，第一条为首帖。发言人必须在频道里、当时在职，否则换成频道里的其他在职成员。"""
        if start.date() > TODAY:
            return
        fixed = []
        for login, text, minutes in posts:
            when = start + timedelta(minutes=minutes)
            if login not in MEMBERS[channel] or not alive(login, when):
                cands = [l for l in MEMBERS[channel] if alive(l, when)]
                login = R.choice(cands)
            fixed.append((login, text, when))
        root_login, root_text, root_when = fixed[0]
        post = {"team": TEAM, "channel": channel, "user": root_login, "message": root_text, "create_at": self.ts(root_when)}
        if len(fixed) > 1:
            post["replies"] = [{"user": l, "message": t, "create_at": self.ts(w)} for l, t, w in fixed[1:]]
        if R.random() < 0.35:
            reactors = R.sample(sorted(MEMBERS[channel] - {root_login}), min(R.randint(1, 4), len(MEMBERS[channel]) - 1))
            post["reactions"] = [{"user": r, "emoji_name": R.choice(["+1", "ok_hand", "white_check_mark", "raised_hands", "eyes"]), "create_at": self.ts(root_when + timedelta(minutes=R.randint(1, 90)))} for r in reactors if alive(r, root_when)]
        self.lines.append({"type": "post", "post": post})

    def dm(self, a, b, posts, start: datetime):
        if start.date() > TODAY or not alive(a, start) or not alive(b, start):
            return
        self.lines.append({"type": "direct_channel", "direct_channel": {"members": sorted([a, b])}})
        for login, text, minutes in posts:
            self.lines.append({"type": "direct_post", "direct_post": {"channel_members": sorted([a, b]), "user": login, "message": text,
                                                                        "create_at": self.ts(start + timedelta(minutes=minutes))}})


def workday_time(d: date, h0=9, h1=18):
    return datetime(d.year, d.month, d.day, R.randint(h0, h1 - 1), R.randint(0, 59))


def stories(out):
    for when, channel, posts in THREADS:
        out.thread(channel, [(who(s)["login"], fill(t), m) for s, t, m in posts], datetime.fromisoformat(when))


def erp(out):
    o = Odoo()
    users = {u["id"]: u["login"].split("@")[0] for u in o.read("res.users", [("active", "in", [True, False])], ["login"])}
    orders = o.read("sale.order", [], ["name", "partner_id", "user_id", "date_order", "amount_total", "state", "client_order_ref", "note", "commitment_date"])
    lines = defaultdict(list)
    for l in o.read("sale.order.line", [], ["order_id", "product_id", "product_uom_qty"]):
        lines[l["order_id"][0]].append(l)
    ops = [p["login"] for p in staff("S-OPS", "商务专员")]
    wh = [p["login"] for p in staff("WH", "仓管员")] + [p["login"] for p in staff("WH", "物流专员")]
    cust_by_name = {c["name"]: c for c in CUST}
    for so in orders:
        rep = users.get(so["user_id"] and so["user_id"][0])
        c = cust_by_name.get(so["partner_id"][1])
        if not rep or not c or rep not in BY_LOGIN:
            continue
        dept = BY_LOGIN[rep]["dept"]
        ch = REGION_CH.get(dept)
        d = datetime.fromisoformat(so["date_order"]).date()
        items = "、".join(f"{l['product_id'][1].split('] ')[-1].replace('青岫 ', '')} ×{int(l['product_uom_qty'])}" for l in lines[so["id"]][:4])
        amount = f"{so['amount_total']:,.0f}"
        if not ch:
            continue
        if so["state"] == "cancel":
            out.thread(ch, [(rep, f"{c['short']} 的 {so['name']} 取消了，{R.choice(['客户新店选址没谈下来', '客户改成租赁方案了，回头重新报', '预算被总部砍了', '客户选了竞品，价格差太多', '重复下单，取消一张'])}。@{R.choice(ops)} 帮忙在 ERP 里取消一下", 0),
                            (R.choice(ops), "已取消", R.randint(10, 120))], workday_time(d))
            continue
        if so["state"] != "sale" or R.random() > 0.55:
            continue
        op = R.choice(ops)
        extra = R.choice(["", "", "客户要求下周三前到。", "要开专票，开票信息已经更新在客户资料里。", "门店地址和上次不一样，看订单备注。",
                          f"客户 PO 号 {so['client_order_ref']}。" if so["client_order_ref"] else "", "麻烦优先，客户催得紧🙏"])
        posts = [(rep, f"{c['short']} 下单了：{items}，合计 ¥{amount}，单号 {so['name']}。@{op} 麻烦安排{extra}", 0),
                 (op, R.choice(["收到", "收到，已确认库存", "好的，今天下午提交仓库", "收到，整机库存够，配件要等明天到货"]), R.randint(5, 90))]
        if R.random() < 0.6:
            w = R.choice(wh)
            posts.append((w, R.choice([f"已发，安驰物流单号 AC{R.randint(10000000, 99999999)}", f"已发顺路快递 SF{R.randint(1000000000, 9999999999)}",
                                       "已出库，明天提货", "今天发不了，明早第一车"]), R.randint(180, 1600)))
        if R.random() < 0.15:
            posts.append((rep, R.choice(["客户问能不能分两批送？", "客户说收到了，谢谢！", "客户反馈少了一个奶缸，帮查下", "安装时间约在周五"]), R.randint(1700, 4000)))
        out.thread(ch, posts, workday_time(d))
        if R.random() < 0.08:
            mgr = BY_NO.get(BY_LOGIN[rep].get("manager"), {}).get("login")
            if mgr:
                out.dm(rep, mgr, [(rep, f"{R.choice(['领导', '老大', '经理'])}，{c['short']} 这单 {so['name']} 客户想再要 2 个点折扣，可以吗？", 0),
                                  (mgr, R.choice(["最多 1 个点，维保送半年", "不行，这个价格已经是底线了", "可以，但付款改成款到发货", "先别答应，下午电话说"]), R.randint(5, 120))],
                       workday_time(d - timedelta(days=1)))
    # 逾期应收提醒
    ar = [p["login"] for p in staff("FIN", "应收会计")]
    invs = o.read("account.move", [("move_type", "=", "out_invoice"), ("state", "=", "posted"), ("payment_state", "in", ["not_paid", "partial"]),
                                   ("invoice_date_due", "<", TODAY.isoformat())], ["name", "partner_id", "invoice_user_id", "amount_residual", "invoice_date_due"])
    for inv in invs:
        due = date.fromisoformat(inv["invoice_date_due"])
        rep = users.get(inv["invoice_user_id"] and inv["invoice_user_id"][0])
        if not rep or rep not in BY_LOGIN:
            continue
        for days in (15, 45, 90):
            when = due + timedelta(days=days)
            if when > TODAY or R.random() < 0.3:
                continue
            out.thread("finance-ar", [(R.choice(ar), f"@{rep} {inv['partner_id'][1]} 的发票 {inv['name']} 还有 ¥{inv['amount_residual']:,.0f} 未回，已逾期 {days} 天，麻烦跟进", 0),
                                      (rep, R.choice(["客户说月底前付", "老板在出差，下周回来安排", "客户对上次维修费用有异议，在沟通", "已经催了，客户说资金紧张，能不能分两次", "好的，今天打电话", "客户说已经付了，麻烦查下是不是没认款"]), R.randint(20, 600))],
                       workday_time(when))
    # 采购到货
    for po in o.read("purchase.order", [("state", "=", "purchase")], ["name", "partner_id", "date_approve", "user_id"]):
        if R.random() < 0.6 or not po["date_approve"]:
            continue
        d = datetime.fromisoformat(po["date_approve"]).date() + timedelta(days=R.randint(3, 12))
        buyer = users.get(po["user_id"] and po["user_id"][0])
        out.thread("logistics", [(R.choice(wh), f"{po['partner_id'][1]} 的 {po['name']} 到货了，{R.choice(['已入库', '数量核对无误，待质检', '少了 1 箱，已拍照联系供应商', '外箱有压痕，抽检中'])}" + (f" @{buyer}" if buyer else ""), 0)], workday_time(d))
    # 周排产
    mos = o.read("mrp.production", [], ["name", "product_id", "product_qty", "date_start", "state"])
    weekly = defaultdict(list)
    for mo in mos:
        d = datetime.fromisoformat(mo["date_start"]).date()
        weekly[d - timedelta(days=d.weekday())].append(mo)
    planner = [p["login"] for p in staff("MFG", "计划员")]
    for monday, items in weekly.items():
        body = "\n".join(f"• {m['name']} {m['product_id'][1].split('] ')[-1].replace('青岫 ', '')} ×{int(m['product_qty'])}" for m in items[:12])
        out.thread("production", [(R.choice(planner), f"本周排产（{monday.month}/{monday.day} 起）：\n{body}\n缺料情况见 ERP 补货报表。", 0),
                                  (staff("MFG", "生产经理")[0]["login"], R.choice(["收到", "S2 Pro 那批先上，客户催", "周三下午设备保养，产能少半天"]), R.randint(20, 200))],
                   datetime(monday.year, monday.month, monday.day, 8, 40))


IT_QA = [
    ("打印机又卡纸了，3 楼那台", "我上去看一下"), ("ERP 密码忘了，怎么重置？", "登录页点「重置密码」，邮件会发到公司邮箱。收不到的话私信我"),
    ("新电脑什么时候能到？", "这周五，到了我通知你"), ("会议室的投屏连不上", "用 HDMI 线吧，无线投屏器在修"),
    ("统一登录提示账号被锁定", "连续输错 5 次会锁 15 分钟，我先帮你解开"), ("怎么申请代码库权限？", "找你们经理在代码托管里把你加到对应组织"),
    ("手机能装 IM 吗？", "可以，应用商店搜 Mattermost，服务器地址填公司 IM 的地址"), ("知识库登录不进去", "知识库只能用统一登录，点「青岫统一登录」按钮"),
    ("报销系统在哪里？", "ERP → 费用，拍照上传发票就行"), ("VPN 很慢", "试试切到上海节点"), ("Excel 打开 ERP 导出的表格乱码", "用 WPS 或者选 UTF-8 导入"),
    ("电脑一直弹更新", "晚上下班前点更新，别关机"), ("邮箱满了", "已给你扩到 10G"), ("新同事入职需要开哪些账号？", "HR 提交入职单后统一登录、IM、邮箱自动开，ERP 和代码库要部门经理另外申请"),
]
OFF = [
    ("今天食堂有红烧肉！", ["冲", "已经没了😭"]), ("谁有充电宝借我用下", ["前台有"]), ("周五团建去哪？", ["太湖骑车", "密室逃脱！", "听行政的"]),
    ("出一台 9 成新显示器，200 元", ["私聊"]), ("楼下新开的面馆不错", ["哪家？", "排队太长"]), ("下雨了，谁的电动车没收衣服🙃", []),
    ("今天咖啡机的豆子换了，埃塞的，试试", ["酸味好明显", "喜欢！"]), ("捡到一个工牌，在前台", []), ("年会节目有人一起吗？缺一个吉他", ["我会一点"]),
]
HR = [
    "本周五下午 3 点生日会，本月寿星请准时到 2 楼茶水间🎂", "年度体检预约已开放，请在本月 25 日前完成预约", "本月考勤异常请在 5 号前在 ERP 里补卡",
    "周六上午 9–12 点园区停电检修，服务器机房有 UPS 不受影响", "空调统一 26℃，请下班随手关", "端午节发粽子，下午到前台领",
]


def routine(out):
    d = date(2025, 1, 2)
    everyone = [p["login"] for p in PEOPLE]
    it = [p["login"] for p in staff("IT")]
    hr = [p["login"] for p in staff("HR", "行政专员")]
    sales_ops = staff("S-OPS", "销售运营主管")[0]["login"]
    while d <= TODAY:
        if d.weekday() < 5:
            if R.random() < 0.35:
                q, a = R.choice(IT_QA)
                asker = R.choice(everyone)
                out.thread("it-help", [(asker, q, 0), (R.choice(it), a, R.randint(3, 60))], workday_time(d))
            if R.random() < 0.25:
                t, replies = R.choice(OFF)
                out.thread("off-topic", [(R.choice(everyone), t, 0)] + [(R.choice(everyone), r, R.randint(1, 30)) for r in replies], workday_time(d, 11, 19))
            if d.weekday() == 4:
                out.thread("sales-center", [(sales_ops, "提醒：本周周报今天下班前在 ERP 里更新商机阶段和下周跟进计划，周一早会过。", 0)], datetime(d.year, d.month, d.day, 10, 0))
            if d.day in (3, 18) or R.random() < 0.03:
                out.thread("hr-notice", [(R.choice(hr), R.choice(HR), 0)], workday_time(d))
        d += timedelta(days=1)


def tickets(out):
    path = OUT / "tickets.json"
    if not path.exists():
        return
    for t in load("tickets.json"):
        when = datetime.fromisoformat(t["created"])
        eng = t.get("engineer")
        posts = [(t["dispatcher"], f"【{t['priority']}】{t['customer']}，{t['model']}（机身号 {t['serial']}）：{t['symptom']}。" + (f"@{eng} 麻烦{R.choice(['明天上门', '今天下午过去看下', '先电话指导', '安排一下'])}" if eng else "待派工"), 0)]
        if eng:
            posts.append((eng, R.choice(["收到", "好的，已联系客户约了时间", "这家我上个月去过，估计是老问题"]), R.randint(10, 120)))
            if t.get("result"):
                posts.append((eng, t["result"], R.randint(600, 4000)))
        out.thread("service", posts, when)


def post_lines():
    out = Out()
    stories(out)
    erp(out)
    routine(out)
    tickets(out)
    print("posts", sum(1 for l in out.lines if l["type"] == "post"), "dm", sum(1 for l in out.lines if l["type"] == "direct_post"))
    return out.lines
