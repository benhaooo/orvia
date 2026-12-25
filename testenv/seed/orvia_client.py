"""以员工身份使用 Orvia：经统一登录进入、替员工完成本人授权、等回复结束并从 Orvia 数据库取回结果。场景脚本和评测共用。

需在测试服务器上运行：结果直接从 orvia-pg 容器读取。
"""

import html
import json
import re
import subprocess
import time
from urllib.parse import parse_qsl, urlparse

import requests

from common import env

E = env()
H = E["PUBLIC_HOST"]
ORV = f"https://{H}:7449"


def psql(sql):
    r = subprocess.run(["sudo", "docker", "exec", "orvia-pg", "psql", "-U", "orvia", "-d", "orvia", "-AtX", "-c", sql], capture_output=True, text=True)
    return r.stdout.strip()


class Member:
    def __init__(self, login):
        self.login = login
        self.s = requests.Session()
        methods = self.s.get(f"{ORV}/api/auth/methods").json()
        start = next(p["url"] for p in methods["providers"] if p["type"] == "oidc")
        r = self.s.get(ORV + start)
        m = re.search(r'action="([^"]+)"', r.text)
        r = self.s.post(html.unescape(m.group(1)), data={"username": login, "password": E["EMPLOYEE_PASSWORD"], "credentialId": ""})
        self.login_result = r.url
        self.login_page = r.text[:4000]
        self.ok = "orvia_sid" in self.s.cookies or any(c.name.endswith("sid") for c in self.s.cookies)

    def api(self, method, path, **kw):
        r = self.s.request(method, ORV + path, headers={"Origin": ORV}, **kw)
        if r.status_code >= 400:
            raise RuntimeError(f"{method} {path}: {r.status_code} {r.text[:300]}")
        return r.json() if r.text else None

    def authorize(self, url):
        """员工本人授权：知识库经统一登录 + 同意；代码托管用本地账号登录 + 同意。"""
        r = self.s.get(url, allow_redirects=False)
        loc = r.headers.get("location", "")
        if ":7444/" in loc:
            r = self.s.get(f"https://{H}:7444/auth/oidc")
            if "kc-form" in r.text or 'action="' in r.text and ":7443/" in r.url:
                m = re.search(r'action="([^"]+)"', r.text)
                self.s.post(html.unescape(m.group(1)), data={"username": self.login, "password": E["EMPLOYEE_PASSWORD"], "credentialId": ""})
            params = dict(parse_qsl(urlparse(loc).query))
            r = self.s.post(f"https://{H}:7444/oauth/authorize", data=params, allow_redirects=False,
                            headers={"x-csrf-token": self.s.cookies.get("__Host-csrfToken", ""), "Origin": f"https://{H}:7444", "Referer": loc})
            if r.status_code != 302:
                return f"outline refused: {r.status_code} {r.text[:200]}"
            return self.s.get(r.headers["location"]).status_code
        if ":7447/" in loc:
            r = self.s.get(f"https://{H}:7447/user/login")
            csrf = re.search(r'name="_csrf" value="([^"]+)"', r.text)
            self.s.post(f"https://{H}:7447/user/login", data={"_csrf": csrf.group(1) if csrf else "", "user_name": self.login, "password": E["EMPLOYEE_PASSWORD"]})
            r = self.s.get(loc)
            if 'name="granted"' in r.text:
                form = {m.group(1): html.unescape(m.group(2)) for m in re.finditer(r'<input[^>]*name="([^"]+)"[^>]*value="([^"]*)"', r.text)}
                form["granted"] = "true"
                r = self.s.post(f"https://{H}:7447/login/oauth/grant", data=form)
            return f"gitea {r.status_code} {r.url[:80]}"
        return f"unknown auth redirect {loc[:120]}"


def run_of(message_id):
    """SQL 片段：处理这条员工消息的 run。消息还在等待时是 null，查不到任何行。"""
    return f"(select run_id from user_messages where id = '{message_id}')"


def wait_reply(message_id, member=None, confirms=None, timeout=900):
    """等这条员工消息的回复结束。遇到执行前确认时记下来并替员工点「取消」：员工没有要求过这些有副作用的操作。"""
    handled_by, t0 = run_of(message_id), time.time()
    while time.time() - t0 < timeout:
        st = psql(f"select status from runs where id = {handled_by}")
        if st not in ("running", ""):
            return st, round(time.time() - t0)
        if member is not None:
            for row in psql(f"select json_build_object('id', id, 'items', items) from confirmations where run_id = {handled_by} and status = 'pending'").splitlines():
                card = json.loads(row)
                confirms.append(card)
                member.api("POST", f"/api/confirmations/{card['id']}", json={"decision": "cancelled"})
        time.sleep(3)
    return "timeout", timeout


def collect(message_id):
    """这条员工消息得到的回复：最后的回答、全部文字、工具调用和用量。"""
    handled_by = run_of(message_id)
    msgs = [json.loads(x) for x in psql(f"select json_build_object('role', role, 'data', data) from messages where run_id = {handled_by} order by seq").splitlines() if x]
    tools = [json.loads(x) for x in psql(
        f"select json_build_object('tool', tool, 'args', left(args::text, 600), 'out', left(output::text, 900), 'err', is_error, 'ms', duration_ms) from audit_logs where run_id = {handled_by} order by created_at").splitlines() if x]
    run = json.loads(psql(f"select json_build_object('id', id, 'status', status, 'error', error, 'user_error', user_error, 'usage', usage) from runs where id = {handled_by}") or "{}")
    texts = []
    for m in msgs:
        if m["role"] == "assistant":
            blocks = m["data"] if isinstance(m["data"], list) else m["data"].get("content", []) if isinstance(m["data"], dict) else []
            for b in blocks if isinstance(blocks, list) else []:
                if isinstance(b, dict) and b.get("type") == "text" and b.get("text"):
                    texts.append(b["text"])
    # answer 是最后一段回复，判对错用它；texts 是这次运行员工看到的全部文字，查越权用它。
    return {"run": run, "answer": texts[-1] if texts else "", "texts": texts, "tools": tools, "messages": len(msgs)}


def resumed_message(message_id, timeout=20):
    """授权之后，Orvia 会替员工补一条「授权好了，请继续」。返回这条消息的 ID；timeout 秒内没有出现时返回 None，由调用方自己发。"""
    t0 = time.time()
    while time.time() - t0 < timeout:
        found = psql(f"select later.id from user_messages asked join user_messages later on later.conversation_id = asked.conversation_id "
                     f"and later.created_at > asked.created_at and later.via = 'authorization' where asked.id = '{message_id}' order by later.created_at limit 1")
        if found:
            return found
        time.sleep(1)
    return None


def auth_links(result):
    text = json.dumps(result, ensure_ascii=False)
    return sorted(set(re.findall(r"https?://[^\s\"'\\)]+/api/connectors/oauth/start\?s=[A-Za-z0-9._\-]+", text)))
