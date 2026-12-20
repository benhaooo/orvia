"""按部门和职位稳定地挑人，供各系统的内容生成使用。"""

from common import company

D = company()
PEOPLE = D["people"]
BY_NO = {p["no"]: p for p in PEOPLE}
BY_LOGIN = {p["login"]: p for p in PEOPLE}


def staff(dept=None, title=None, active_only=True):
    out = []
    for p in PEOPLE:
        if dept and not (p["dept"] == dept or (dept.endswith("*") and p["dept"].startswith(dept[:-1]))):
            continue
        if title and title not in p["title"]:
            continue
        if active_only and p["status"] != "active":
            continue
        out.append(p)
    return out


def who(spec: str) -> dict:
    """spec 形如 "S-EC:销售经理#2"（部门:职位关键字#序号）或员工登录名。"""
    if ":" not in spec:
        return BY_LOGIN[spec]
    dept, rest = spec.split(":", 1)
    title, _, idx = rest.partition("#")
    found = staff(dept or None, title or None, active_only=False)
    if not found:
        raise KeyError(spec)
    return found[(int(idx) if idx else 0) % len(found)]


def head(dept: str) -> dict:
    return next(p for p in PEOPLE if p["dept"] == dept)
