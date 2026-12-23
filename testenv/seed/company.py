"""虚构企业「青岫商用咖啡设备有限公司」的主数据：组织、员工、客户、供应商、产品。

所有系统（统一登录、ERP、IM、代码库、知识库）都从这里取同一批人和公司，保证跨系统对得上。
固定随机种子，重复运行得到同样的数据。运行：uv run --with pypinyin python company.py > company.json
"""

import json
import random
import sys
from datetime import date, timedelta

from pypinyin import lazy_pinyin

R = random.Random(2026)
DOMAIN = "qingxiu.example"
TODAY = date(2026, 12, 19)

COMPANY = {
    "name": "青岫商用咖啡设备有限公司",
    "short": "青岫",
    "en": "Qingxiu Coffee Equipment Co., Ltd.",
    "founded": "2016-04-12",
    "address": "江苏省苏州市吴中区甪直镇凌港路 88 号",
    "phone": "0512-6655 0000",
    "tax_id": "91320506MA1XQ0000X",
    "business": "商用意式与全自动咖啡机、磨豆机、冷萃设备的研发、生产、销售与售后服务；客户为连锁咖啡、酒店、写字楼、烘焙与经销商。",
}

OFFICES = {
    "SZ": "苏州总部（工厂）",
    "SH": "上海办事处",
    "SZN": "深圳办事处",
    "BJ": "北京办事处",
    "CD": "成都办事处",
}

SURNAMES = (
    "王李张刘陈杨赵黄周吴徐孙胡朱高林何郭马罗梁宋郑谢韩唐冯于董程曹袁邓许傅沈曾彭吕苏卢蒋蔡贾丁魏薛叶余潘杜戴夏钟汪田任姜范方石姚谭廖邹熊金陆郝孔白崔康毛邱秦江史顾侯邵孟龙万段雷钱汤尹黎易常武乔贺赖龚文"
)
GIVEN_M = "伟 强 磊 军 洋 勇 杰 涛 斌 超 明 刚 平 辉 鹏 华 飞 鑫 波 宁 浩 凯 健 俊 帆 帅 旭 宇 晨 博 文 龙 林 峰 亮 成 立 鸣 昊 哲 睿 泽 子豪 志强 建华 国庆 晓东 海涛 振宇 嘉豪 思远 一鸣 俊杰 家乐 天翔 子轩 浩然 宇航 明哲 文博".split()
GIVEN_F = "芳 娜 敏 静 丽 艳 娟 霞 燕 玲 婷 雪 琳 晶 颖 倩 洁 慧 欣 悦 媛 薇 蕾 璐 瑶 怡 佳 楠 萍 丹 晓雯 雨欣 思琪 梦瑶 欣怡 佳怡 诗涵 雅婷 晓燕 婉清 子涵 可欣 嘉怡 若曦 心怡 梓萱 一诺 语桐 安琪 静怡".split()
EN_NAMES_M = "Kevin Jason Leo Eric Tony Allen Frank Jack Ryan Vincent Henry Peter".split()
EN_NAMES_F = "Amy Grace Cindy Lily Vivian Iris Sharon Coco Joy Nancy Wendy Elaine".split()

# (代码, 名称, 上级代码, 办公地, [(职位, 人数, 职级)])，第一个职位是部门负责人
DEPARTMENTS = [
    ("GM", "总经办", None, "SZ", [("总经理", 1, "M5"), ("副总经理（营销）", 1, "M4"), ("副总经理（运营）", 1, "M4"), ("总经理助理", 1, "P3")]),
    ("SALES", "销售中心", "GM", "SH", [("销售中心总监", 1, "M4")]),
    ("S-EC", "华东销售部", "SALES", "SH", [("华东区域经理", 1, "M2"), ("高级销售经理", 3, "P4"), ("销售经理", 6, "P3"), ("销售助理", 2, "P2")]),
    ("S-SC", "华南销售部", "SALES", "SZN", [("华南区域经理", 1, "M2"), ("高级销售经理", 2, "P4"), ("销售经理", 4, "P3"), ("销售助理", 1, "P2")]),
    ("S-NC", "华北销售部", "SALES", "BJ", [("华北区域经理", 1, "M2"), ("高级销售经理", 1, "P4"), ("销售经理", 4, "P3"), ("销售助理", 1, "P2")]),
    ("S-SW", "西南销售部", "SALES", "CD", [("西南区域经理", 1, "M2"), ("销售经理", 3, "P3"), ("销售助理", 1, "P2")]),
    ("S-KA", "大客户部", "SALES", "SH", [("大客户部经理", 1, "M3"), ("大客户经理", 4, "P4"), ("解决方案工程师", 1, "P4")]),
    ("S-CH", "渠道部", "SALES", "SZ", [("渠道经理（负责人）", 1, "M2"), ("渠道经理", 3, "P3"), ("渠道专员", 1, "P2")]),
    ("S-OPS", "销售运营部", "SALES", "SZ", [("销售运营主管", 1, "M1"), ("商务专员", 2, "P2"), ("投标专员", 1, "P3")]),
    ("MKT", "市场部", "GM", "SH", [("市场总监", 1, "M3"), ("品牌经理", 1, "P4"), ("新媒体运营", 2, "P2"), ("市场活动专员", 1, "P2"), ("咖啡培训师", 1, "P3")]),
    ("SVC", "售后服务部", "GM", "SZ", [("售后服务经理", 1, "M2"), ("客服主管", 1, "P3"), ("客服专员", 3, "P2"), ("售后工程师", 9, "P3"), ("备件专员", 1, "P2")]),
    ("RD", "研发中心", "GM", "SZ", [("研发总监", 1, "M4")]),
    ("RD-HW", "硬件部", "RD", "SZ", [("硬件经理", 1, "M2"), ("结构工程师", 3, "P4"), ("电子工程师", 3, "P4"), ("热力学工程师", 1, "P5")]),
    ("RD-FW", "嵌入式软件部", "RD", "SZ", [("嵌入式软件经理", 1, "M2"), ("嵌入式工程师", 5, "P3")]),
    ("RD-CLOUD", "云平台部", "RD", "SH", [("云平台经理", 1, "M2"), ("后端工程师", 3, "P4"), ("前端工程师", 2, "P3"), ("运维工程师", 1, "P3")]),
    ("RD-QA", "测试部", "RD", "SZ", [("测试经理", 1, "M1"), ("测试工程师", 3, "P3")]),
    ("RD-PM", "产品管理部", "RD", "SH", [("产品总监", 1, "M3"), ("产品经理", 2, "P4")]),
    ("SCM", "供应链中心", "GM", "SZ", [("供应链总监", 1, "M4")]),
    ("PUR", "采购部", "SCM", "SZ", [("采购经理", 1, "M2"), ("采购工程师", 2, "P3"), ("采购专员", 2, "P2")]),
    ("MFG", "生产部", "SCM", "SZ", [("生产经理", 1, "M2"), ("计划员", 2, "P3"), ("班组长", 3, "P3"), ("装配技工", 12, "P1")]),
    ("QA", "质量部", "SCM", "SZ", [("质量经理", 1, "M2"), ("质量工程师", 2, "P3"), ("检验员", 2, "P1")]),
    ("WH", "仓储物流部", "SCM", "SZ", [("仓储物流主管", 1, "M1"), ("仓管员", 4, "P1"), ("物流专员", 2, "P2")]),
    ("FIN", "财务部", "GM", "SZ", [("财务总监", 1, "M4"), ("财务经理", 1, "M2"), ("总账会计", 1, "P3"), ("应收会计", 2, "P2"), ("应付会计", 1, "P2"), ("出纳", 1, "P2")]),
    ("HR", "人力资源部", "GM", "SZ", [("人力资源经理", 1, "M2"), ("招聘专员", 2, "P2"), ("薪酬绩效专员", 1, "P3"), ("行政专员", 1, "P2")]),
    ("IT", "信息技术部", "GM", "SZ", [("IT 经理", 1, "M2"), ("系统管理员", 1, "P3"), ("ERP 实施顾问", 1, "P3")]),
    ("LEGAL", "法务部", "GM", "SH", [("法务经理", 1, "M2"), ("法务专员", 1, "P2")]),
]

# 销售员负责的区域与省份，客户按省份分给对应区域
REGIONS = {
    "S-EC": ["上海", "江苏", "浙江", "安徽", "江西", "福建"],
    "S-SC": ["广东", "广西", "海南", "湖南"],
    "S-NC": ["北京", "天津", "河北", "山东", "辽宁", "山西", "河南"],
    "S-SW": ["四川", "重庆", "云南", "贵州", "陕西"],
}
CITIES = {
    "上海": ["上海"], "江苏": ["苏州", "南京", "无锡", "常州", "南通"], "浙江": ["杭州", "宁波", "温州", "绍兴"],
    "安徽": ["合肥", "芜湖"], "江西": ["南昌"], "福建": ["厦门", "福州", "泉州"], "广东": ["深圳", "广州", "东莞", "佛山", "珠海"],
    "广西": ["南宁", "桂林"], "海南": ["海口", "三亚"], "湖南": ["长沙"], "北京": ["北京"], "天津": ["天津"],
    "河北": ["石家庄"], "山东": ["青岛", "济南", "烟台"], "辽宁": ["大连", "沈阳"], "山西": ["太原"], "河南": ["郑州"],
    "四川": ["成都", "绵阳"], "重庆": ["重庆"], "云南": ["昆明", "大理"], "贵州": ["贵阳"], "陕西": ["西安"],
}


def pinyin(name: str) -> str:
    return "".join(lazy_pinyin(name))


def phone() -> str:
    return f"1{R.choice('3578')}{R.randint(0, 9)}0000{R.randint(1000, 9999)}"


def make_people():
    people, used_names, used_login = [], set(), {}
    seq = 0

    def new_person(dept, title, level, office, manager=None):
        nonlocal seq
        female = R.random() < (0.62 if dept in ("HR", "FIN", "MKT", "S-OPS", "LEGAL") else 0.3)
        while True:
            name = R.choice(SURNAMES) + R.choice(GIVEN_F if female else GIVEN_M)
            if name not in used_names:
                break
        used_names.add(name)
        seq += 1
        hire = date(2016, 5, 1) + timedelta(days=R.randint(0, (date(2026, 11, 20) - date(2016, 5, 1)).days))
        if level.startswith("M") and hire > date(2024, 6, 1):
            hire = hire - timedelta(days=R.randint(700, 2000))
        return {
            "no": f"QX{seq:04d}", "name": name, "gender": "female" if female else "male",
            "dept": dept, "title": title, "level": level, "office": office, "manager": manager,
            "hire_date": hire.isoformat(), "phone": phone(), "status": "active", "employment": "正式",
        }

    heads = {}
    for code, _, parent, office, roles in DEPARTMENTS:
        head_title, _, head_level = roles[0]
        parent_head = heads.get(parent)
        head = new_person(code, head_title, head_level, office, parent_head)
        people.append(head)
        heads[code] = head["no"]
        for title, count, level in roles[1:]:
            for _ in range(count):
                off = office
                if code == "SVC" and title == "售后工程师":
                    off = R.choice(["SZ", "SZ", "SH", "SZN", "BJ", "CD"])
                people.append(new_person(code, title, level, off, head["no"]))
    # 总经理没有上级；副总分管各中心
    gm = heads["GM"]
    vp_sales = next(p for p in people if p["title"] == "副总经理（营销）")["no"]
    vp_ops = next(p for p in people if p["title"] == "副总经理（运营）")["no"]
    for p in people:
        if p["title"] in ("销售中心总监", "市场总监", "售后服务经理"):
            p["manager"] = vp_sales
        if p["title"] in ("供应链总监", "研发总监"):
            p["manager"] = vp_ops if p["title"] == "供应链总监" else gm

    # 真实企业里会出现的情况：同名、英文名、实习生、外包、试用期、已离职、长假、刚入职
    sales_rep = next(p for p in people if p["dept"] == "S-EC" and p["title"] == "销售经理")
    worker = next(p for p in people if p["dept"] == "MFG" and p["title"] == "装配技工")
    sales_rep["name"], worker["name"] = "王磊", "王磊"
    for p in R.sample([p for p in people if p["dept"].startswith(("S-", "MKT", "RD"))], 14):
        p["en_name"] = R.choice(EN_NAMES_F if p["gender"] == "female" else EN_NAMES_M)
    for d in ("RD-CLOUD", "MKT", "HR"):
        seq_p = new_person(d, "实习生", "P0", dict((c, o) for c, _, _, o, _ in DEPARTMENTS)[d], heads[d])
        seq_p.update(employment="实习", hire_date="2026-07-06")
        people.append(seq_p)
    for title in ("售后工程师", "售后工程师"):
        p = new_person("SVC", title, "P2", R.choice(["BJ", "SZN"]), heads["SVC"])
        p.update(employment="外包", vendor="苏州捷修技术服务有限公司")
        people.append(p)
    for p in R.sample([p for p in people if p["level"] in ("P2", "P3") and p["employment"] == "正式"], 4):
        p["status"] = "left"
        p["left_date"] = (TODAY - timedelta(days=R.randint(10, 200))).isoformat()
    newbie = new_person("S-SC", "销售经理", "P3", "SZN", heads["S-SC"])
    newbie.update(hire_date="2026-12-14", employment="试用")
    people.append(newbie)
    on_leave = R.choice([p for p in people if p["gender"] == "female" and p["status"] == "active" and p["level"].startswith("P")])
    on_leave["note"] = "产假中（2026-10-08 至 2027-02-05）"

    for p in people:
        base = pinyin(p["name"])
        n = used_login.get(base, 0) + 1
        used_login[base] = n
        p["login"] = base if n == 1 else f"{base}{n}"
        p["email"] = f"{p['login']}@{DOMAIN}"
        if p["employment"] == "外包":
            p["email"] = f"{p['login']}@jiexiu-service.example"
        p["office_name"] = OFFICES[p["office"]]
    return people


CHAINS = "拾叁 南屿 栖木 半山 鹿野 一隅 白昼 野径 森屿 慢岛 浮光 青果 北纬 暖阳 澄园 观山 槿岸 云朵 枫糖 麦穗".split()
BIZ_TYPES = [
    ("连锁咖啡", "{c}{b}咖啡", "餐饮管理有限公司", (20, 260)),
    ("精品咖啡馆", "{b}咖啡工作室", "咖啡店", (1, 3)),
    ("酒店", "{c}{b}酒店", "酒店管理有限公司", (2, 14)),
    ("烘焙连锁", "{b}烘焙", "食品有限公司", (8, 120)),
    ("写字楼/企业食堂", "{c}{b}科技园", "物业服务有限公司", (2, 20)),
    ("高校", "{c}{b}学院", "后勤服务中心", (2, 10)),
    ("经销商", "{c}{b}商贸", "商贸有限公司", (0, 0)),
    ("便利店", "{b}便利", "商业连锁有限公司", (50, 900)),
]


def make_customers(people):
    reps = {d: [p["no"] for p in people if p["dept"] == d and p["title"] in ("销售经理", "高级销售经理") and p["status"] == "active"] for d in REGIONS}
    ka_reps = [p["no"] for p in people if p["dept"] == "S-KA" and p["title"] == "大客户经理"]
    ch_reps = [p["no"] for p in people if p["dept"] == "S-CH" and "渠道经理" in p["title"]]
    customers, used = [], set()
    for i in range(190):
        region = R.choices(list(REGIONS), weights=[45, 25, 20, 10])[0]
        prov = R.choice(REGIONS[region])
        city = R.choice(CITIES[prov])
        kind, pattern, suffix, stores = R.choices(BIZ_TYPES, weights=[22, 20, 14, 8, 10, 4, 14, 3])[0]
        while True:
            brand = R.choice(CHAINS) + R.choice(["", "", "里", "集", "社", "家"])
            short = pattern.format(c="" if kind in ("连锁咖啡", "烘焙连锁", "便利店", "精品咖啡馆") else city, b=brand)
            if short not in used:
                break
        used.add(short)
        legal = f"{city}{brand}{suffix}" if kind != "精品咖啡馆" else f"{city}{short}"
        owner = R.choice(reps[region])
        tier = "C"
        if kind in ("连锁咖啡", "便利店") and R.random() < 0.35:
            owner, tier = R.choice(ka_reps), "KA"
        elif kind == "经销商":
            owner, tier = R.choice(ch_reps), "渠道"
        elif R.random() < 0.3:
            tier = "B"
        contact_count = 1 if kind == "精品咖啡馆" else R.randint(2, 4)
        contacts = []
        for _ in range(contact_count):
            f = R.random() < 0.5
            contacts.append({
                "name": R.choice(SURNAMES) + R.choice(GIVEN_F if f else GIVEN_M),
                "role": R.choice(["老板", "采购", "店长", "运营总监", "设备负责人", "财务"]) if kind != "精品咖啡馆" else "店主",
                "phone": phone(),
            })
        customers.append({
            "id": f"C{i + 1:04d}", "name": legal, "short": short, "kind": kind, "tier": tier,
            "province": prov, "city": city, "region": region, "owner": owner,
            "stores": R.randint(*stores) if stores[1] else None,
            "payment_term": R.choices(["款到发货", "月结30天", "月结60天", "预付30%尾款发货前结清"], weights=[35, 35, 15, 15])[0],
            "credit_limit": R.choice([0, 50000, 100000, 300000, 800000]) if tier != "C" else 0,
            "since": (date(2017, 1, 1) + timedelta(days=R.randint(0, 3400))).isoformat(),
            "contacts": contacts,
        })
    return customers


VENDORS = [
    ("苏州精冲钣金制品有限公司", "钣金件", "苏州", "月结60天"),
    ("昆山恒拓精密机械有限公司", "冲煮头与机加工件", "昆山", "月结60天"),
    ("宁波甬泰电器配件有限公司", "加热管与温控器", "宁波", "月结30天"),
    ("意华流体科技（上海）有限公司", "振动泵与旋转泵（进口代理）", "上海", "预付50%"),
    ("深圳迅联电子有限公司", "主控板 PCBA", "深圳", "月结60天"),
    ("东莞触界显示科技有限公司", "触摸屏", "东莞", "月结30天"),
    ("无锡德锐电源有限公司", "电源模块", "无锡", "月结30天"),
    ("温州正川流体阀门有限公司", "电磁阀与管路件", "温州", "月结30天"),
    ("苏州锦程包装材料有限公司", "纸箱与泡沫", "苏州", "月结30天"),
    ("佛山锐磨刀具有限公司", "磨豆刀盘", "佛山", "月结30天"),
    ("上海硅宝密封件有限公司", "食品级硅胶密封件", "上海", "月结30天"),
    ("常州恒温锅炉制造有限公司", "不锈钢锅炉", "常州", "月结60天"),
    ("杭州清源净水设备有限公司", "净水滤芯", "杭州", "月结30天"),
    ("苏州速达快递有限公司", "快递", "苏州", "月结30天"),
    ("苏州安驰物流有限公司", "整车与零担物流", "苏州", "月结30天"),
    ("江苏华耀五金有限公司", "螺丝与五金", "苏州", "月结30天"),
    ("上海优采办公用品有限公司", "办公用品", "上海", "款到发货"),
    ("苏州吴中区甪直镇物业公司", "厂房租赁与物业", "苏州", "季付"),
    ("杭州云筑科技有限公司", "云服务器与短信", "杭州", "预付"),
    ("厦门立信流量计有限公司", "流量计", "厦门", "月结30天"),
    ("苏州捷修技术服务有限公司", "外包售后人员", "苏州", "月结30天"),
    ("深圳微控半导体有限公司", "MCU 与传感器", "深圳", "预付30%"),
]

# (内部编码, 名称, 类别, 单位, 售价, 成本, 类型 product|consu|service, 是否自制)
PRODUCTS = [
    ("QX-S1", "青岫 S1 半自动意式咖啡机（单头）", "整机/半自动", "台", 12800, 6900, "product", True),
    ("QX-S2", "青岫 S2 半自动意式咖啡机（双头）", "整机/半自动", "台", 23800, 12600, "product", True),
    ("QX-S2P", "青岫 S2 Pro 多锅炉意式咖啡机（双头）", "整机/半自动", "台", 32800, 17100, "product", True),
    ("QX-A3", "青岫 A3 全自动咖啡机", "整机/全自动", "台", 36000, 19800, "product", True),
    ("QX-A5", "青岫 A5 全自动咖啡机（双豆仓带奶系统）", "整机/全自动", "台", 58000, 31500, "product", True),
    ("QX-A5L", "青岫 A5 Lite 全自动咖啡机（便利店版）", "整机/全自动", "台", 26800, 15200, "product", True),
    ("QX-C1", "青岫 C1 冷萃咖啡机", "整机/冷萃", "台", 8600, 4300, "product", True),
    ("QX-G60", "青岫 G60 定量磨豆机", "磨豆机", "台", 4200, 2100, "product", True),
    ("QX-G80", "青岫 G80 定量磨豆机（商用大刀盘）", "磨豆机", "台", 6800, 3500, "product", True),
    ("QX-W2", "青岫 W2 净水系统", "配套设备", "套", 3200, 1700, "product", False),
    ("AC-PITCHER-600", "不锈钢拉花奶缸 600ml", "配件", "个", 128, 42, "product", False),
    ("AC-BASKET-58", "58mm 双份粉碗", "配件", "个", 95, 28, "product", False),
    ("AC-TAMPER-58", "58mm 压粉锤", "配件", "个", 260, 85, "product", False),
    ("AC-KNOCKBOX", "渣桶", "配件", "个", 180, 60, "product", False),
    ("SP-GASKET-58", "冲煮头密封圈 58mm（食品级硅胶）", "备件", "个", 45, 6, "product", False),
    ("SP-SHOWER-58", "分水网 58mm", "备件", "个", 85, 18, "product", False),
    ("SP-HEATER-1600", "加热管 1600W", "备件", "个", 420, 135, "product", False),
    ("SP-HEATER-3000", "加热管 3000W", "备件", "个", 680, 220, "product", False),
    ("SP-PUMP-ULKA", "振动泵 EX5", "备件", "个", 560, 210, "product", False),
    ("SP-PUMP-ROT", "旋转泵 R200", "备件", "个", 1680, 760, "product", False),
    ("SP-MAINBOARD-V3", "主控板 V3.2", "备件", "块", 1880, 640, "product", False),
    ("SP-MAINBOARD-V4", "主控板 V4.0（A 系列）", "备件", "块", 2680, 910, "product", False),
    ("SP-TOUCH-7", "7 寸触摸屏", "备件", "块", 980, 360, "product", False),
    ("SP-FLOWMETER", "流量计", "备件", "个", 320, 95, "product", False),
    ("SP-VALVE-3W", "三通电磁阀", "备件", "个", 380, 120, "product", False),
    ("SP-BURR-64", "磨豆刀盘 64mm", "备件", "副", 460, 150, "product", False),
    ("SP-BURR-83", "磨豆刀盘 83mm", "备件", "副", 780, 260, "product", False),
    ("SP-BOILER-1.5", "不锈钢锅炉 1.5L", "备件", "个", 1250, 520, "product", False),
    ("SP-BOILER-5", "不锈钢锅炉 5L", "备件", "个", 2300, 980, "product", False),
    ("SP-PSU-24", "电源模块 24V", "备件", "个", 360, 118, "product", False),
    ("SP-MILK-MODULE", "奶系统模块（A5）", "备件", "套", 3600, 1450, "product", False),
    ("RM-HOUSING-S", "S 系列机身钣金组件", "原材料", "套", 0, 820, "product", False),
    ("RM-HOUSING-A", "A 系列机身钣金组件", "原材料", "套", 0, 1450, "product", False),
    ("RM-GROUPHEAD", "E61 型冲煮头组件", "原材料", "个", 0, 690, "product", False),
    ("RM-BREWUNIT", "全自动冲泡单元", "原材料", "个", 0, 2350, "product", False),
    ("RM-CARTON-L", "整机包装箱（大）", "原材料", "个", 0, 48, "product", False),
    ("RM-CARTON-S", "整机包装箱（小）", "原材料", "个", 0, 22, "product", False),
    ("RM-SCREW-KIT", "整机五金包", "原材料", "包", 0, 35, "product", False),
    ("RM-MCU", "主控 MCU（QX32F4）", "原材料", "颗", 0, 38, "product", False),
    ("CS-DESCALER", "青岫专用除垢剂 1L", "耗材", "瓶", 88, 21, "consu", False),
    ("CS-TABLET-100", "冲煮头清洁片（100 片）", "耗材", "盒", 128, 32, "consu", False),
    ("CS-FILTER", "净水滤芯（W2 用）", "耗材", "支", 480, 150, "consu", False),
    ("CS-MILKCLEAN", "奶系统清洁液 1L", "耗材", "瓶", 98, 26, "consu", False),
    ("SV-INSTALL", "上门安装调试", "服务", "次", 600, 0, "service", False),
    ("SV-TRAIN", "咖啡师操作培训（半天）", "服务", "次", 1500, 0, "service", False),
    ("SV-CARE-STD", "年度维保合同（标准，每台）", "服务", "台·年", 2400, 0, "service", False),
    ("SV-CARE-PRO", "年度维保合同（尊享，每台，含备件）", "服务", "台·年", 4800, 0, "service", False),
    ("SV-REPAIR", "上门维修工时", "服务", "小时", 300, 0, "service", False),
    ("SV-TRAVEL", "差旅费（外埠上门）", "服务", "次", 800, 0, "service", False),
]

# 整机物料清单（BOM）：(组件编码, 数量)
BOMS = {
    "QX-S1": [("RM-HOUSING-S", 1), ("RM-GROUPHEAD", 1), ("SP-BOILER-1.5", 1), ("SP-HEATER-1600", 1), ("SP-PUMP-ULKA", 1), ("SP-MAINBOARD-V3", 1), ("SP-PSU-24", 1), ("SP-VALVE-3W", 1), ("SP-FLOWMETER", 1), ("SP-GASKET-58", 1), ("SP-SHOWER-58", 1), ("RM-SCREW-KIT", 1), ("RM-CARTON-S", 1)],
    "QX-S2": [("RM-HOUSING-S", 1), ("RM-GROUPHEAD", 2), ("SP-BOILER-5", 1), ("SP-HEATER-3000", 1), ("SP-PUMP-ROT", 1), ("SP-MAINBOARD-V3", 1), ("SP-PSU-24", 1), ("SP-VALVE-3W", 2), ("SP-FLOWMETER", 2), ("SP-GASKET-58", 2), ("SP-SHOWER-58", 2), ("RM-SCREW-KIT", 1), ("RM-CARTON-L", 1)],
    "QX-S2P": [("RM-HOUSING-S", 1), ("RM-GROUPHEAD", 2), ("SP-BOILER-5", 1), ("SP-BOILER-1.5", 2), ("SP-HEATER-3000", 1), ("SP-HEATER-1600", 2), ("SP-PUMP-ROT", 1), ("SP-MAINBOARD-V4", 1), ("SP-TOUCH-7", 1), ("SP-PSU-24", 1), ("SP-VALVE-3W", 2), ("SP-FLOWMETER", 2), ("RM-SCREW-KIT", 1), ("RM-CARTON-L", 1)],
    "QX-A3": [("RM-HOUSING-A", 1), ("RM-BREWUNIT", 1), ("SP-BOILER-1.5", 1), ("SP-HEATER-1600", 1), ("SP-PUMP-ULKA", 1), ("SP-MAINBOARD-V4", 1), ("SP-TOUCH-7", 1), ("SP-BURR-64", 1), ("SP-PSU-24", 1), ("SP-FLOWMETER", 1), ("RM-SCREW-KIT", 1), ("RM-CARTON-L", 1)],
    "QX-A5": [("RM-HOUSING-A", 1), ("RM-BREWUNIT", 1), ("SP-BOILER-1.5", 2), ("SP-HEATER-1600", 2), ("SP-PUMP-ULKA", 2), ("SP-MAINBOARD-V4", 1), ("SP-TOUCH-7", 1), ("SP-BURR-64", 2), ("SP-MILK-MODULE", 1), ("SP-PSU-24", 1), ("SP-FLOWMETER", 1), ("RM-SCREW-KIT", 1), ("RM-CARTON-L", 1)],
    "QX-A5L": [("RM-HOUSING-A", 1), ("RM-BREWUNIT", 1), ("SP-BOILER-1.5", 1), ("SP-HEATER-1600", 1), ("SP-PUMP-ULKA", 1), ("SP-MAINBOARD-V4", 1), ("SP-TOUCH-7", 1), ("SP-BURR-64", 1), ("SP-PSU-24", 1), ("RM-SCREW-KIT", 1), ("RM-CARTON-L", 1)],
    "QX-C1": [("RM-HOUSING-S", 1), ("SP-PUMP-ULKA", 1), ("SP-MAINBOARD-V3", 1), ("SP-PSU-24", 1), ("SP-VALVE-3W", 1), ("RM-SCREW-KIT", 1), ("RM-CARTON-S", 1)],
    "QX-G60": [("SP-BURR-64", 1), ("SP-MAINBOARD-V3", 1), ("SP-PSU-24", 1), ("RM-SCREW-KIT", 1), ("RM-CARTON-S", 1)],
    "QX-G80": [("SP-BURR-83", 1), ("SP-MAINBOARD-V3", 1), ("SP-PSU-24", 1), ("RM-SCREW-KIT", 1), ("RM-CARTON-S", 1)],
}

# 组件由哪个供应商供货
SUPPLY = {
    "RM-HOUSING-S": 0, "RM-HOUSING-A": 0, "RM-GROUPHEAD": 1, "RM-BREWUNIT": 1, "SP-HEATER-1600": 2, "SP-HEATER-3000": 2,
    "SP-PUMP-ULKA": 3, "SP-PUMP-ROT": 3, "SP-MAINBOARD-V3": 4, "SP-MAINBOARD-V4": 4, "SP-TOUCH-7": 5, "SP-PSU-24": 6,
    "SP-VALVE-3W": 7, "RM-CARTON-L": 8, "RM-CARTON-S": 8, "SP-BURR-64": 9, "SP-BURR-83": 9, "SP-GASKET-58": 10,
    "SP-SHOWER-58": 1, "SP-BOILER-1.5": 11, "SP-BOILER-5": 11, "QX-W2": 12, "CS-FILTER": 12, "RM-SCREW-KIT": 15,
    "SP-FLOWMETER": 19, "RM-MCU": 21, "SP-MILK-MODULE": 1, "AC-PITCHER-600": 15, "AC-BASKET-58": 1, "AC-TAMPER-58": 1,
    "AC-KNOCKBOX": 15, "CS-DESCALER": 12, "CS-TABLET-100": 12, "CS-MILKCLEAN": 12,
}


def main():
    people = make_people()
    data = {
        "company": COMPANY, "domain": DOMAIN, "today": TODAY.isoformat(), "offices": OFFICES,
        "departments": [{"code": c, "name": n, "parent": p, "office": o} for c, n, p, o, _ in DEPARTMENTS],
        "people": people, "customers": make_customers(people),
        "vendors": [{"id": f"V{i + 1:03d}", "name": n, "category": c, "city": city, "payment_term": t} for i, (n, c, city, t) in enumerate(VENDORS)],
        "products": [{"code": c, "name": n, "category": cat, "uom": u, "price": p, "cost": cost, "type": t, "made": m} for c, n, cat, u, p, cost, t, m in PRODUCTS],
        "boms": BOMS, "supply": {k: VENDORS[v][0] for k, v in SUPPLY.items()}, "regions": REGIONS,
    }
    json.dump(data, sys.stdout, ensure_ascii=False, indent=1)


if __name__ == "__main__":
    main()
