"""知识库（Outline）：作者本人经统一登录发文档；保密集合只加指定成员；开启知识库自带的 MCP 服务。

uv run --with requests python seed/outline.py
"""

import html
import re

import requests

from common import env
from docs_content import COLLECTIONS
from mattermost import CHANNELS
from people import PEOPLE, who

E = env()
BASE = f"https://{E['PUBLIC_HOST']}:7444"
TOKENS = {}


def login(username):
    if username in TOKENS:
        return TOKENS[username]
    s = requests.Session()
    r = s.get(f"{BASE}/auth/oidc")
    m = re.search(r'action="([^"]+)"', r.text)
    r = s.post(html.unescape(m.group(1)), data={"username": username, "password": E["EMPLOYEE_PASSWORD"], "credentialId": ""})
    tok = s.cookies.get("accessToken")
    if not tok:
        raise RuntimeError(f"outline login failed: {username}")
    TOKENS[username] = tok
    return tok


def api(user, method, **body):
    r = requests.post(f"{BASE}/api/{method}", headers={"Authorization": f"Bearer {login(user)}"}, json=body)
    if r.status_code >= 400:
        raise RuntimeError(f"{method}: {r.status_code} {r.text[:300]}")
    return r.json().get("data")


def main():
    admin = who("IT:IT 经理")["login"]
    api(admin, "teams.update", name="青岫知识库", preferences={"mcp": True})
    me = api(admin, "auth.info")
    users = {}
    groups = {
        "a7": [p["login"] for p in PEOPLE if p["status"] == "active" and next(f for n, *_, f in CHANNELS if n == "a7-project")(p)],
        "hr": [p["login"] for p in PEOPLE if p["status"] == "active" and (p["dept"] == "HR" or p["title"] in ("总经理", "销售中心总监"))],
    }
    # 一部分员工登录过知识库：各部门负责人、私有集合成员、文档作者、以及随机一半员工
    active = [p["login"] for p in PEOPLE if p["status"] == "active"]
    authors = {who(d["author"])["login"] if ":" in d["author"] else d["author"] for c in COLLECTIONS for d in c["docs"]} & set(active)
    logins = authors | set(sum(groups.values(), [])) | {p["login"] for p in PEOPLE if p["level"].startswith("M") and p["status"] == "active"} | set(active[::2])
    for l in sorted(logins):
        users[l] = api(l, "auth.info")["user"]["id"]
    existing = {c["name"]: c["id"] for c in api(admin, "collections.list", limit=100)}
    for c in COLLECTIONS:
        if c["name"] in existing:
            continue
        # 保密集合由该部门的人创建，IT 管理员不是成员
        owner = who(c["docs"][0]["author"])["login"] if c["visibility"] else admin
        owner = owner if owner in users else admin
        cid = api(owner, "collections.create", name=c["name"], description=c["description"],
                  permission=None if c["visibility"] else "read_write", sharing=False)["id"]
        if c["visibility"]:
            for l in groups[c["visibility"]]:
                if l != owner:
                    api(owner, "collections.add_user", id=cid, userId=users[l], permission="read_write")
        for d in c["docs"]:
            author = who(d["author"])["login"] if ":" in d["author"] else d["author"]
            if author not in users or (c["visibility"] and author not in groups[c["visibility"]]):
                author = owner  # 作者已离职（账号停用）时由集合负责人代发
            api(author, "documents.create", title=d["title"], text=d["text"], collectionId=cid, publish=True)
        print(c["name"], len(c["docs"]))
    for name in ("Welcome", "欢迎"):
        if name in existing:
            api(admin, "collections.delete", id=existing[name])
    print("users", len(users), "admin", me["user"]["name"])


if __name__ == "__main__":
    main()
