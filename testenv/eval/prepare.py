"""评测前的一次性准备：让题目里用到的员工都授权好知识库（研发人员还有代码托管），再拍快照。

授权只能从对话里拿到链接，所以替每位员工开一个对话，请经营助手查一下知识库和代码库，跟着授权链接走完。
做完后运行 eval/snapshot.sh save：快照会同时保存 Orvia 里的授权令牌，和知识库、代码托管里的授权记录保持一致。
  uv run --with requests,pyyaml,'psycopg[binary]' python eval/prepare.py
"""

import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "seed"))

import truth  # noqa: E402
from orvia_client import Member, auth_links, collect, psql, wait_reply  # noqa: E402
from run import load_cases  # noqa: E402

PROBES = {
    "wiki": "请用知识库列出我能看到的合集名称，只要名称。",
    "git": "请用代码托管列出我能看到的仓库名称，只要名称。",
}


def has_token(login, slug):
    return psql(f"select 1 from connector_tokens t join users u on u.id = t.user_id join connectors c on c.id = t.connector_id "
                f"where u.email = '{login}@qingxiu.example' and c.slug = '{slug}'") == "1"


def has_gitea(login):
    return bool(truth.q("gitea", "select 1 from \"user\" where lower_name = %s", login))


def authorize(login, slug):
    m = Member(login)
    if not m.ok:
        return "login failed"
    agents = {a["name"]: a for a in m.api("GET", "/api/agents")}
    conv = m.api("POST", "/api/conversations", json={"agentId": agents["经营助手"]["id"]})
    for _ in range(2):
        message = m.api("POST", f"/api/conversations/{conv['id']}/messages", json={"text": PROBES[slug]})["messageId"]
        wait_reply(message, m, [], timeout=300)
        for u in auth_links(collect(message)):
            m.authorize(u)
        if has_token(login, slug):
            return "ok"
    return "still missing"


def main():
    cases = [c for c in load_cases([]) if c.get("ask") and c.get("authorize", True) and not c.get("revoke")]
    need = {}
    for c in cases:
        need.setdefault(c["as"], {"wiki"})
        if c["agent"] in ("研发助手", "经营助手") and has_gitea(c["as"]):
            need[c["as"]].add("git")
    for login, slugs in sorted(need.items()):
        for slug in sorted(slugs):
            state = "already" if has_token(login, slug) else authorize(login, slug)
            print(login, slug, state, flush=True)


if __name__ == "__main__":
    main()
