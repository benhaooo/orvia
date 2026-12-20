"""企业 IM（Mattermost）：团队、频道、员工账号与两年的聊天记录，用官方批量导入。

uv run python seed/mattermost.py base   # 团队、频道、账号
uv run python seed/mattermost.py posts  # 聊天记录（需要 ERP 流水和工单已生成）
"""

import json
import subprocess
import sys
import time
import zipfile
from datetime import datetime, timedelta, timezone

from common import ROOT, company, env
from people import PEOPLE, head, staff

E = env()
D = company()
TEAM = "qingxiu"
CST = timezone(timedelta(hours=8))

# (名称, 显示名, 类型 O 公开 / P 私有, 用途, 成员筛选)
CHANNELS = [
    ("town-square", "公司公告", "O", "公司级通知。非行政人员请勿在此闲聊。", lambda p: True),
    ("off-topic", "随便聊", "O", "吃喝玩乐、二手转让、失物招领", lambda p: True),
    ("hr-notice", "人事行政通知", "O", "考勤、假期、福利、办公室事务", lambda p: True),
    ("it-help", "IT 支持", "O", "账号、电脑、网络、打印机、ERP 使用问题。紧急情况打 IT 值班电话 8000。", lambda p: True),
    ("sales-center", "销售中心", "O", "销售政策、价格、周报", lambda p: p["dept"].startswith("S-") or p["dept"] in ("SALES",) or p["title"] in ("副总经理（营销）", "市场总监")),
    ("sales-east", "销售-华东", "O", "华东区客户与订单", lambda p: p["dept"] in ("S-EC", "S-OPS") or p["title"] in ("销售中心总监", "物流专员")),
    ("sales-south", "销售-华南", "O", "华南区客户与订单", lambda p: p["dept"] in ("S-SC", "S-OPS") or p["title"] in ("销售中心总监", "物流专员")),
    ("sales-north", "销售-华北", "O", "华北区客户与订单", lambda p: p["dept"] in ("S-NC", "S-OPS") or p["title"] in ("销售中心总监", "物流专员")),
    ("sales-southwest", "销售-西南", "O", "西南区客户与订单", lambda p: p["dept"] in ("S-SW", "S-OPS") or p["title"] in ("销售中心总监", "物流专员")),
    ("sales-ka", "大客户", "O", "连锁与便利店大客户", lambda p: p["dept"] in ("S-KA", "S-OPS") or p["title"] in ("销售中心总监", "售后服务经理")),
    ("sales-channel", "渠道", "O", "经销商管理、返利、窜货", lambda p: p["dept"] in ("S-CH", "S-OPS") or p["title"] in ("销售中心总监",)),
    ("marketing", "市场部", "O", "展会、新媒体、培训", lambda p: p["dept"] == "MKT"),
    ("service", "售后服务", "O", "报修、派工、疑难故障", lambda p: p["dept"] == "SVC" or p["title"] in ("销售中心总监", "质量经理", "嵌入式软件经理", "硬件经理")),
    ("service-parts", "售后-备件", "O", "备件申请、发货、旧件返回", lambda p: p["title"] in ("备件专员", "售后服务经理", "客服主管") or p["dept"] in ("WH", "PUR")),
    ("rd", "研发中心", "O", "研发全体", lambda p: p["dept"].startswith("RD")),
    ("rd-hw", "研发-硬件", "O", "", lambda p: p["dept"] == "RD-HW"),
    ("rd-fw", "研发-嵌入式", "O", "固件开发与发布", lambda p: p["dept"] == "RD-FW" or p["title"] in ("测试经理",)),
    ("rd-cloud", "研发-云平台", "O", "云平台、小程序、IoT", lambda p: p["dept"] == "RD-CLOUD"),
    ("rd-qa", "研发-测试", "O", "", lambda p: p["dept"] == "RD-QA"),
    ("product", "产品讨论", "O", "需求、路线图、竞品", lambda p: p["dept"] in ("RD-PM",) or p["level"] in ("M2", "M3", "M4") and p["dept"].startswith(("RD", "S", "MKT")) or p["title"] == "售后服务经理"),
    ("production", "生产计划", "O", "周排产、缺料、交期", lambda p: p["dept"] in ("MFG", "WH", "PUR", "SCM") and p["title"] != "装配技工" or p["dept"] == "S-OPS" or p["title"] == "质量经理"),
    ("quality", "质量问题", "O", "来料、制程、客诉质量问题", lambda p: p["dept"] == "QA" or p["level"].startswith("M") and p["dept"] in ("MFG", "PUR", "RD-HW", "SVC") or p["title"] in ("班组长",)),
    ("purchase", "采购", "O", "", lambda p: p["dept"] in ("PUR", "SCM") or p["title"] == "应付会计"),
    ("logistics", "仓储物流", "O", "发货、到货、盘点", lambda p: p["dept"] == "WH" or p["dept"] == "S-OPS" or p["title"] == "备件专员"),
    ("finance-ar", "应收催款", "O", "逾期账款跟进", lambda p: p["dept"] == "FIN" or p["level"] in ("M2", "M3", "M4") and p["dept"].startswith("S") or p["dept"] == "S-OPS"),
    ("a7-project", "A7 项目组", "P", "QX-A7 新一代全自动，2027 Q1 上市", lambda p: p["dept"] in ("RD-PM", "RD-HW", "RD-FW", "RD-QA") or p["title"] in ("研发总监", "市场总监", "采购工程师", "质量工程师", "后端工程师")),
    ("management", "管理层", "P", "仅限总监及以上", lambda p: p["level"] in ("M3", "M4", "M5")),
    ("bidding", "招投标", "P", "投标文件、报价策略（保密）", lambda p: p["dept"] == "S-KA" or p["title"] in ("投标专员", "法务经理", "财务经理", "销售中心总监")),
    ("hr-internal", "人力内部", "P", "薪酬、绩效、人事异动（保密）", lambda p: p["dept"] == "HR" or p["title"] == "总经理"),
]


def ms(dt: datetime) -> int:
    return int(dt.replace(tzinfo=CST).timestamp() * 1000)


def base_lines():
    lines = [{"type": "version", "version": 1},
             {"type": "team", "team": {"name": TEAM, "display_name": "青岫", "type": "I", "description": D["company"]["name"]}}]
    for name, display, typ, purpose, _ in CHANNELS:
        lines.append({"type": "channel", "channel": {"team": TEAM, "name": name, "display_name": display, "type": typ, "purpose": purpose, "header": purpose}})
    for p in PEOPLE:
        chans = [{"name": n, "roles": "channel_user"} for n, _, _, _, f in CHANNELS if f(p)]
        u = {
            "username": p["login"], "email": p["email"], "password": E["EMPLOYEE_PASSWORD"], "auth_service": "",
            "first_name": p["name"], "last_name": "", "nickname": p.get("en_name", ""), "position": p["title"], "locale": "zh-CN",
            "roles": "system_user system_admin" if p["dept"] == "IT" and p["level"].startswith("M") else "system_user",
            "teams": [{"name": TEAM, "roles": "team_user team_admin" if p["dept"] in ("IT", "HR") and p["level"].startswith("M") else "team_user", "channels": chans}],
            "notify_props": {"desktop": "mention", "mobile": "mention"},
        }
        if p["status"] == "left":
            u["delete_at"] = ms(datetime.fromisoformat(p["left_date"] + "T18:00:00"))
        lines.append({"type": "user", "user": u})
    return lines


def mmctl(*args, check=True):
    cmd = ["sudo", "docker", "compose", "exec", "-T", "mattermost", "mmctl", "--local", *args]
    r = subprocess.run(cmd, cwd=ROOT, capture_output=True, text=True)
    if check and r.returncode:
        raise RuntimeError(r.stderr or r.stdout)
    return r.stdout


def do_import(lines, name):
    path = ROOT / "mm-import" / f"{name}.zip"
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as z:
        z.writestr("import.jsonl", "\n".join(json.dumps(l, ensure_ascii=False) for l in lines))
    mmctl("import", "upload", f"/import/{name}.zip")
    files = mmctl("import", "list", "available")
    fname = next(l.strip() for l in files.splitlines() if l.strip().endswith(f"{name}.zip"))
    out = mmctl("import", "process", fname, "--json")
    job = json.loads(out)
    job = (job[0] if isinstance(job, list) else job)["id"]
    for _ in range(600):
        st = json.loads(mmctl("import", "job", "show", job, "--json"))
        st = st[0] if isinstance(st, list) else st
        if st["status"] in ("success", "error", "canceled"):
            print(name, st["status"], st.get("data", {}).get("error", ""))
            return st
        time.sleep(2)


def main():
    what = sys.argv[1] if len(sys.argv) > 1 else "base"
    if what == "base":
        do_import(base_lines(), "base")
    elif what == "posts":
        from mm_posts import post_lines
        do_import([{"type": "version", "version": 1}] + post_lines(), "posts")


if __name__ == "__main__":
    main()
