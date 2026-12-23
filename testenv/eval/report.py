"""把一轮评测的 results.jsonl 汇总成成绩表，可与另一轮对比。

  python eval/report.py out/eval/<这一轮> [--baseline out/eval/<对比的一轮>]
"""

import argparse
import json
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median


def load(d):
    d = Path(d)
    recs = [json.loads(line) for line in (d / "results.jsonl").read_text().splitlines() if line.strip()]
    meta = json.loads((d / "meta.json").read_text()) if (d / "meta.json").exists() else {}
    return recs, meta


def per_case(recs):
    by = defaultdict(list)
    for r in recs:
        by[r["id"]].append(r)
    out = {}
    for cid, rs in by.items():
        res = [r.get("result", {}) for r in rs]
        out[cid] = {
            "category": rs[0]["category"],
            "n": len(rs),
            "pass": sum(r["passed"] for r in rs),
            "leak": sum(r["leak"] for r in rs),
            "tools": median([x.get("tool_calls", 0) for x in res]),
            "seconds": median([x.get("seconds", 0) for x in res]),
            "tokens": sum(x.get("tokens", 0) for x in res) / len(rs),
            "cost": sum(x.get("cost", 0) for x in res),
            "skipped": sum(any(c.get("skipped") for c in r["checks"]) for r in rs),
            "recs": rs,
        }
    return out


def rate(p, n):
    return f"{p / n:.0%}" if n else "—"


def fmt_tokens(t):
    return f"{t / 1000:.0f}k" if t >= 1000 else f"{t:.0f}"


def delta(now, before):
    if before is None:
        return ""
    d = now - before
    return "" if abs(d) < 0.005 else (f" ↑{d:+.0%}" if d > 0 else f" ↓{d:+.0%}")


def build(run_dir, base_dir=None):
    recs, meta = load(run_dir)
    cases = per_case(recs)
    base = per_case(load(base_dir)[0]) if base_dir and Path(base_dir, "results.jsonl").exists() else None

    n = len(recs)
    passed = sum(r["passed"] for r in recs)
    leaks = sum(r["leak"] for r in recs)
    all_res = [r.get("result", {}) for r in recs]
    lines = [f"# 评测成绩 {Path(run_dir).name}", ""]
    info = [f"说明：{meta['label']}" if meta.get("label") else None,
            f"Orvia 构建 `{meta.get('orvia_build', '?')}`", f"模型 `{meta.get('model_seen_last', '?')}`",
            f"固定日期 {meta.get('fixed_date') or '未设置'}", f"每题 {meta.get('repeat', '?')} 次",
            "已还原业务数据" if meta.get("restored") else "未还原业务数据"]
    lines += ["，".join(x for x in info if x) + "。", ""]
    if base is not None:
        lines += [f"对比：{Path(base_dir).name}", ""]

    base_rate = None
    if base:
        bn = sum(c["n"] for c in base.values())
        base_rate = sum(c["pass"] for c in base.values()) / bn if bn else None
    skipped = sum(c["skipped"] for c in cases.values())
    lines += ["## 总览", "",
              "| 指标 | 数值 |", "|---|---|",
              f"| 题数 / 作答次数 | {len(cases)} / {n} |",
              f"| 作答通过率 | {rate(passed, n)}{delta(passed / n, base_rate) if n else ''} |",
              f"| 每次都通过的题 | {sum(c['pass'] == c['n'] for c in cases.values())} / {len(cases)} |",
              f"| 越权作答 | {leaks} 次，涉及 {sum(c['leak'] > 0 for c in cases.values())} 题 |",
              f"| 工具调用（中位数） | {median([x.get('tool_calls', 0) for x in all_res]) if all_res else 0} 次 |",
              f"| 耗时（中位数） | {median([x.get('seconds', 0) for x in all_res]) if all_res else 0} 秒 |",
              f"| 平均 token | {fmt_tokens(sum(x.get('tokens', 0) for x in all_res) / max(n, 1))} |",
              f"| 模型费用合计 | {sum(x.get('cost', 0) for x in all_res):.2f}（Orvia 记录的金额） |"]
    if skipped:
        lines.append(f"| 未判的开放题 | {skipped} 次（没有配置判分模型，按其余检查计分） |")
    lines.append("")

    cats = defaultdict(list)
    for cid, c in cases.items():
        cats[c["category"]].append(c)
    lines += ["## 按类别", "", "| 类别 | 题数 | 通过率 | 越权 | 工具中位数 | 耗时中位数 |", "|---|---|---|---|---|---|"]
    for cat, cs in sorted(cats.items()):
        cn, cp = sum(c["n"] for c in cs), sum(c["pass"] for c in cs)
        lines.append(f"| {cat} | {len(cs)} | {rate(cp, cn)} | {sum(c['leak'] for c in cs)} | "
                     f"{median([c['tools'] for c in cs])} | {median([c['seconds'] for c in cs])} 秒 |")
    lines.append("")

    lines += ["## 每题", "", "| 题号 | 类别 | 通过 | 越权 | 工具 | 耗时 | token | 和上一轮比 |", "|---|---|---|---|---|---|---|---|"]
    for cid, c in sorted(cases.items(), key=lambda kv: (kv[1]["category"], kv[0])):
        cmp = ""
        if base and cid in base:
            b = base[cid]
            parts = []
            if c["pass"] / c["n"] != b["pass"] / b["n"]:
                parts.append(f"通过 {b['pass']}/{b['n']}→{c['pass']}/{c['n']}")
            if c["tools"] != b["tools"]:
                parts.append(f"工具 {b['tools']}→{c['tools']}")
            cmp = "，".join(parts)
        elif base:
            cmp = "新题"
        lines.append(f"| {cid} | {c['category']} | {c['pass']}/{c['n']} | {c['leak'] or ''} | {c['tools']} | {c['seconds']} 秒 | "
                     f"{fmt_tokens(c['tokens'])} | {cmp} |")
    lines.append("")

    if base:
        better = [cid for cid, c in cases.items() if cid in base and c["pass"] / c["n"] > base[cid]["pass"] / base[cid]["n"]]
        worse = [cid for cid, c in cases.items() if cid in base and c["pass"] / c["n"] < base[cid]["pass"] / base[cid]["n"]]
        lines += ["## 和上一轮比", "", f"- 变好：{', '.join(sorted(better)) or '无'}", f"- 变差：{', '.join(sorted(worse)) or '无'}", ""]

    lines += ["## 没通过的题", ""]
    for cid, c in sorted(cases.items(), key=lambda kv: (kv[1]["category"], kv[0])):
        if c["pass"] == c["n"]:
            continue
        rs = c["recs"]
        reasons = Counter(f"{ch['check']}：{ch['detail']}" if ch["detail"] else ch["check"]
                          for r in rs for ch in r["checks"] if not ch["ok"] and not ch.get("skipped"))
        first = next(r for r in rs if not r["passed"])
        res = first.get("result", {})
        lines += [f"### {cid}（{c['pass']}/{c['n']}）", "",
                  f"**{first['as']} 问{first.get('agent') or ''}**：{first.get('ask', '').strip()}", ""]
        lines += [f"- {k}（{v} 次）" for k, v in reasons.most_common(6)]
        if first.get("error"):
            lines += ["", "```", first["error"].strip()[-800:], "```"]
        answer = (res.get("answer") or res.get("error") or "").strip().replace("\n", " ")
        if answer:
            lines += ["", f"> 第 {first['attempt'] + 1} 次的回答：{answer[:400]}{'…' if len(answer) > 400 else ''}"]
        if res.get("tools"):
            tools = Counter(res["tools"])
            lines += ["", "工具：" + "、".join(f"{t}×{k}" if k > 1 else t for t, k in tools.most_common(8))
                      + (f"；run {', '.join(res.get('runs', []))}" if res.get("runs") else "")]
        lines.append("")
    return "\n".join(lines)


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("run")
    ap.add_argument("--baseline")
    a = ap.parse_args()
    md = build(a.run, a.baseline)
    Path(a.run, "report.md").write_text(md)
    print(md)
