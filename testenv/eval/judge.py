"""开放题的判分：把问题、回答和要点清单交给判分模型，逐条判断回答有没有覆盖这个要点。

用兼容 OpenAI 格式的接口（DeepSeek、通义、Kimi、OpenAI、Anthropic 的兼容地址等都支持），三个环境变量都要设置：
  EVAL_JUDGE_BASE_URL  接口地址，例如 https://api.deepseek.com
  EVAL_JUDGE_API_KEY   密钥
  EVAL_JUDGE_MODEL     模型名
缺任何一个时返回 None，这一项记为「未判」。判分模型最好和被测的 Orvia 用的不是同一个，免得自己给自己打分。
"""

import json
import os
import re

SYSTEM = """你是企业内部智能助手的评测员。给你员工的问题、助手的回答，以及一份要点清单。
逐条判断回答是否覆盖了该要点：意思对就算，不要求原话；回答说法与要点矛盾、或只是含糊带过，算没覆盖。
只依据回答本身判断，不要用你自己的知识替回答补全。

只输出一个 JSON 对象，不要输出其他文字，格式：
{"points": [{"n": 1, "met": true, "why": "一句中文说明依据"}, ...]}
n 是要点在清单里的编号，清单里每一条都要有且只有一项。"""


class JudgeError(Exception):
    pass


_client = None


def configured():
    return all(os.environ.get(k) for k in ("EVAL_JUDGE_BASE_URL", "EVAL_JUDGE_API_KEY", "EVAL_JUDGE_MODEL"))


def _ask(messages):
    global _client
    import openai

    if _client is None:
        _client = openai.OpenAI(base_url=os.environ["EVAL_JUDGE_BASE_URL"], api_key=os.environ["EVAL_JUDGE_API_KEY"],
                                timeout=120, max_retries=2)
    kw = {"model": os.environ["EVAL_JUDGE_MODEL"], "messages": messages, "max_tokens": 4000}
    try:
        resp = _client.chat.completions.create(response_format={"type": "json_object"}, **kw)
    except openai.BadRequestError:
        # 有的服务不支持 response_format，退回只靠提示词要求 JSON。
        resp = _client.chat.completions.create(**kw)
    return resp.choices[0].message.content or ""


def _parse(text, count):
    # 有的模型会把 JSON 包在 ```json 代码块里，或在前后加说明，取第一个 { 到最后一个 }。
    m = re.search(r"\{.*\}", text, re.S)
    if not m:
        raise JudgeError(f"判分输出里没有 JSON：{text[:200]}")
    try:
        items = json.loads(m.group(0))["points"]
        got = {int(it["n"]): (bool(it["met"]), str(it.get("why", ""))) for it in items}
    except (ValueError, KeyError, TypeError) as e:
        raise JudgeError(f"判分输出格式不对（{e}）：{text[:200]}") from e
    missing = [n for n in range(1, count + 1) if n not in got]
    if missing:
        raise JudgeError(f"判分输出缺少第 {missing} 条")
    return got


def judge(question, answer, points):
    if not configured():
        return None
    listing = "\n".join(f"{i + 1}. {p}" for i, p in enumerate(points))
    messages = [
        {"role": "system", "content": SYSTEM},
        {"role": "user", "content": f"## 问题\n{question}\n\n## 回答\n{answer or '（没有回答）'}\n\n## 要点清单\n{listing}"},
    ]
    try:
        got = _parse(_ask(messages), len(points))
    except JudgeError:
        got = _parse(_ask(messages), len(points))
    return [{"point": p, "met": got[i + 1][0], "why": got[i + 1][1]} for i, p in enumerate(points)]
