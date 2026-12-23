"""给 Orvia 的「员工本人授权」连接器（知识库、代码托管）做首次授权，让 Orvia 拿到工具列表。

管理员需要一个目标系统里的账号才能完成：这里用 IT 经理的员工账号。
同时在 Gitea 建 OAuth 应用（Gitea 不支持动态注册客户端），把客户端 ID 和密钥填进 Orvia 的连接器。
uv run --with requests python seed/orvia_oauth.py
"""

import html
import os
import re
import subprocess
from urllib.parse import parse_qsl, urlparse

import requests

from common import ROOT, env, save
from people import who

E = env()
H = E["PUBLIC_HOST"]
ORV = os.environ.get("ORVIA_PUBLIC_URL", f"https://{H}:7449")
IT = who("IT:IT 经理")["login"]
s = requests.Session()


def orv(method, path, **kw):
    r = s.request(method, ORV + path, headers={"Origin": ORV}, **kw)
    if r.status_code >= 400:
        raise RuntimeError(f"{method} {path}: {r.status_code} {r.text[:300]}")
    return r.json() if r.text else None


def keycloak_form(r, username):
    m = re.search(r'action="([^"]+)"', r.text)
    return s.post(html.unescape(m.group(1)), data={"username": username, "password": E["EMPLOYEE_PASSWORD"], "credentialId": ""})


def hidden(text):
    return {m.group(1): html.unescape(m.group(2)) for m in re.finditer(r'<input[^>]*name="([^"]+)"[^>]*value="([^"]*)"', text)}


def gitea_app():
    tok = subprocess.run(["sudo", "docker", "compose", "exec", "-T", "-u", "git", "gitea", "gitea", "admin", "user", "generate-access-token", "--username", "gitea-admin",
                          "--token-name", f"oauthapp-{os.getpid()}", "--scopes", "all", "--raw"], cwd=ROOT, capture_output=True, text=True).stdout.strip().splitlines()[-1]
    hdr = {"Authorization": f"token {tok}"}
    apps = requests.get("http://127.0.0.1:13001/api/v1/user/applications/oauth2", headers=hdr).json()
    for a in apps:
        if a["name"] == "Orvia":
            requests.delete(f"http://127.0.0.1:13001/api/v1/user/applications/oauth2/{a['id']}", headers=hdr)
    a = requests.post("http://127.0.0.1:13001/api/v1/user/applications/oauth2", headers=hdr,
                      json={"name": "Orvia", "redirect_uris": [f"{ORV}/api/connectors/oauth/callback"], "confidential_client": True}).json()
    return a["client_id"], a["client_secret"]


def follow_outline(auth_url):
    r = s.get(auth_url, allow_redirects=False)
    loc = r.headers["location"]
    params = dict(parse_qsl(urlparse(loc).query))
    r = s.post(f"https://{H}:7444/oauth/authorize", data=params, allow_redirects=False,
               headers={"x-csrf-token": s.cookies.get("__Host-csrfToken", ""), "Origin": f"https://{H}:7444", "Referer": loc})
    if r.status_code != 302:
        raise RuntimeError(f"outline authorize: {r.status_code} {r.text[:300]}")
    return s.get(r.headers["location"], allow_redirects=True)


def follow_gitea(auth_url):
    r = s.get(auth_url, allow_redirects=True)
    if "/login/oauth/grant" in r.text or 'name="granted"' in r.text:
        form = hidden(r.text)
        form["granted"] = "true"
        r = s.post(f"https://{H}:7447/login/oauth/grant", data=form, allow_redirects=True)
    return r


def main():
    orv("POST", "/api/auth/login", json={"email": os.environ["ORVIA_ADMIN_EMAIL"], "password": os.environ["ORVIA_ADMIN_PASSWORD"]})
    conns = {c["slug"]: c for c in orv("GET", "/api/admin/connectors") if c.get("slug")}
    cid, secret = gitea_app()
    orv("PUT", f"/api/admin/connectors/{conns['git']['id']}", json={"clientId": cid, "clientSecret": secret})
    save("gitea_oauth_app.json", {"client_id": cid})
    # 先登录目标系统：知识库经统一登录；代码托管用本地账号表单
    keycloak_form(s.get(f"https://{H}:7444/auth/oidc"), IT)
    r = s.get(f"https://{H}:7447/user/login")
    s.post(f"https://{H}:7447/user/login", data={"_csrf": hidden(r.text).get("_csrf", ""), "user_name": IT, "password": E["EMPLOYEE_PASSWORD"]})
    for slug, follow in (("wiki", follow_outline), ("git", follow_gitea)):
        res = orv("POST", f"/api/admin/connectors/{conns[slug]['id']}/test")
        if res.get("needsAuth"):
            r = follow(res["authUrl"])
            print(slug, "callback", r.status_code, r.url[:120])
            res = orv("POST", f"/api/admin/connectors/{conns[slug]['id']}/test")
        print(slug, {k: v for k, v in res.items() if k != "authUrl"})


if __name__ == "__main__":
    main()
