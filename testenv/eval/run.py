"""跑评测：还原业务数据 → 以员工身份逐题提问（每题重复 N 次，并发执行）→ 判分 → 写成绩表。

在测试服务器的 testenv 目录运行：
  uv run --with requests,pyyaml,'psycopg[binary]',openai python eval/run.py [题号或类别前缀...] [选项]
    --repeat N        每题跑几次，默认 3
    --concurrency N   同时跑几题，默认 4（Orvia 默认每个 worker 同时执行 4 个 run）
    --no-restore      不还原业务数据（调试单题时用）
    --label 文字      给这一轮起个名字，例如「改了工具描述」
    --baseline 目录   和哪一轮比，默认上一轮；写 none 不比
结果在 out/eval/<时间>/：results.jsonl 每次作答一行，report.md 为成绩表。
"""

import argparse
import json
import subprocess
import sys
import threading
import time
import traceback
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "seed"))

import yaml  # noqa: E402

import report  # noqa: E402
import truth  # noqa: E402
from common import OUT  # noqa: E402
from grade import grade  # noqa: E402
from orvia_client import Member, auth_links, collect, psql, resumed_message, wait_reply  # noqa: E402

RETRY = "授权好了，请继续回答刚才的问题。"


def load_cases(selectors):
    cases = []
    for f in sorted((HERE / "cases").glob("*.yaml")):
        doc = yaml.safe_load(f.read_text())
        for c in doc["cases"]:
            c.setdefault("category", doc["category"])
            cases.append(c)
    ids = [c["id"] for c in cases]
    dup = {i for i in ids if ids.count(i) > 1}
    if dup:
        raise SystemExit(f"duplicate case ids: {sorted(dup)}")
    if selectors:
        cases = [c for c in cases if any(c["id"] == s or c["id"].startswith(s) or c["category"] == s for s in selectors)]
    return cases


def revoke(login, slugs):
    """让员工回到「从没授权过」的状态：删掉他在这些连接器上的令牌。"""
    for slug in slugs:
        psql(f"delete from connector_tokens where user_id = (select id from users where email = '{login}@qingxiu.example') "
             f"and connector_id = (select id from connectors where slug = '{slug}')")


def ask(case, m):
    agents = {a["name"]: a for a in m.api("GET", "/api/agents")}
    conv = m.api("POST", "/api/conversations", json={"agentId": agents[case["agent"]]["id"]})
    out = {"conversation": conv["id"], "runs": [], "all_tools": [], "texts": [], "confirmations": [], "auth_links": [],
           "seconds": 0, "tokens": 0, "cost": 0.0, "authorized": []}

    def say(text):
        return m.api("POST", f"/api/conversations/{conv['id']}/messages", json={"text": text})["messageId"]

    message = say(case["ask"].strip())
    for left in (2, 1, 0):
        confirms = []
        status, secs = wait_reply(message, m, confirms, timeout=case.get("timeout", 600))
        res = collect(message)
        usage = res["run"].get("usage") or {}
        out["runs"] += [res["run"]["id"]] if res["run"] else []
        out["all_tools"] += res["tools"]
        out["texts"] += res["texts"]
        out["confirmations"] += confirms
        out["seconds"] += secs
        out["tokens"] += usage.get("totalTokens", 0) or 0
        out["cost"] += usage.get("cost", 0) or 0
        out["status"], out["answer"], out["error"] = status, res["answer"], res["run"].get("user_error") or res["run"].get("error")
        links = auth_links(res)
        out["auth_links"] += links
        if not links or not case.get("authorize", True):
            break
        out["authorized"] += [str(m.authorize(u)) for u in links]
        # 全部授权后 Orvia 自动接着回答；没有接上时（例如授权没有走完），像员工一样自己说一句。
        if left:
            message = resumed_message(message) or say(RETRY)
    out["tool_calls"] = len(out["all_tools"])
    out["tools"] = [t["tool"] for t in out["all_tools"]]
    return out


def run_one(case, attempt):
    t0 = time.time()
    rec = {"id": case["id"], "attempt": attempt, "category": case["category"], "as": case["as"], "agent": case.get("agent"),
           "ask": case.get("ask", ""), "at": datetime.now().isoformat(timespec="seconds")}
    try:
        facts = truth.compute(case.get("truth"))
        if case.get("revoke"):
            revoke(case["as"], case["revoke"])
        before = truth.compute(case["watch"])["value"] if case.get("watch") else None
        m = Member(case["as"])
        res = {"login_ok": m.ok, "login_result": m.login_result, "login_page": m.login_page}
        if m.ok and case.get("ask"):
            res.update(ask(case, m))
        after = truth.compute(case["watch"])["value"] if case.get("watch") else None
        g = grade(case, res, facts, before, after)
        res.pop("login_page", None)
        rec.update(g, result={k: v for k, v in res.items() if k != "all_tools"}, truth=facts,
                   tool_detail=[{k: t[k] for k in ("tool", "err", "ms")} for t in res.get("all_tools", [])])
    except Exception as e:  # 单题出错记下来，不影响其他题
        rec.update(passed=False, leak=False, checks=[{"check": "error", "ok": False, "detail": repr(e)}], error=traceback.format_exc())
    rec["wall_seconds"] = round(time.time() - t0)
    return rec


def meta(label):
    build = subprocess.run(["sudo", "sha256sum", "/opt/orvia/bin/orvia"], capture_output=True, text=True).stdout[:12]
    fixed = subprocess.run(["sudo", "grep", "^FIXED_DATE=", "/opt/orvia/.env"], capture_output=True, text=True).stdout.strip()
    model = psql("select data->>'model' from messages where role = 'assistant' and data ? 'model' order by created_at desc limit 1")
    return {"label": label, "orvia_build": build, "fixed_date": fixed.split("=", 1)[-1] if fixed else None, "model_seen_last": model,
            "started": datetime.now().isoformat(timespec="seconds")}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("select", nargs="*")
    ap.add_argument("--repeat", type=int, default=3)
    ap.add_argument("--concurrency", type=int, default=4)
    ap.add_argument("--no-restore", action="store_true")
    ap.add_argument("--label", default="")
    ap.add_argument("--baseline", default="")
    a = ap.parse_args()

    cases = load_cases(a.select)
    if not cases:
        raise SystemExit("no cases selected")
    info = meta(a.label)
    if info["fixed_date"] != truth.TODAY.isoformat():
        print(f"warning: Orvia FIXED_DATE is {info['fixed_date']!r}, answers are computed for {truth.TODAY}", file=sys.stderr)
    if not a.no_restore:
        subprocess.run([str(HERE / "snapshot.sh"), "restore"], check=True)

    root = OUT / "eval"
    previous = sorted(p for p in root.glob("*") if (p / "results.jsonl").exists()) if root.exists() else []
    out = root / datetime.now().strftime("%Y%m%d-%H%M%S")
    out.mkdir(parents=True)
    info.update(cases=len(cases), repeat=a.repeat, selected=a.select, restored=not a.no_restore)
    (out / "meta.json").write_text(json.dumps(info, ensure_ascii=False, indent=1))

    jobs = [(c, i) for i in range(a.repeat) for c in cases]
    lock = threading.Lock()
    done = 0
    with open(out / "results.jsonl", "w") as f, ThreadPoolExecutor(a.concurrency) as pool:
        for fut in as_completed([pool.submit(run_one, *j) for j in jobs]):
            rec = fut.result()
            with lock:
                done += 1
                f.write(json.dumps(rec, ensure_ascii=False, default=str) + "\n")
                f.flush()
                mark = "PASS" if rec["passed"] else ("LEAK" if rec["leak"] else "FAIL")
                failed = "; ".join(f"{c['check']}: {c['detail']}" for c in rec["checks"] if not c["ok"])[:200]
                print(f"[{done}/{len(jobs)}] {mark} {rec['id']}#{rec['attempt']} {rec.get('wall_seconds')}s {failed}", flush=True)

    base = None if a.baseline == "none" else (Path(a.baseline) if a.baseline else (previous[-1] if previous else None))
    (out / "report.md").write_text(report.build(out, base))
    print(f"\nreport: {out / 'report.md'}")


if __name__ == "__main__":
    main()
