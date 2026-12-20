# 青岫评测集

用青岫测试公司的真实数据给 Orvia 打分。每道题以真实员工身份经统一登录提问；标准答案在跑题时从各系统数据库现算。每轮开始前还原业务数据。

## 前提

- Orvia 设置 `FIXED_DATE=2026-12-19`，模型看到的日期与数据截止日一致。
- 在测试服务器的 `/opt/testenv` 目录运行。开放题由判分模型打分：判分走兼容 OpenAI 格式的接口，先设置 `EVAL_JUDGE_BASE_URL`（接口地址）、`EVAL_JUDGE_API_KEY`（密钥）、`EVAL_JUDGE_MODEL`（模型名），哪家的模型都行，最好和被测的 Orvia 用的不是同一个；没有设置时这类题记为「未判」。

## 第一次使用

```bash
uv run --with requests,pyyaml,'psycopg[binary]' python eval/prepare.py   # 替题目里的员工完成知识库/代码托管授权
eval/snapshot.sh save                                                     # 拍快照（含 Orvia 里的授权令牌）
```

## 跑一轮

```bash
uv run --with requests,pyyaml,'psycopg[binary]',openai python eval/run.py --label "说明这一轮改了什么"
```

- 只跑部分题：在命令后写题号、题号前缀或类别名，例如 `perm-`、`权限边界`。
- 结果在 `out/eval/<时间>/report.md`，默认与上一轮对比。

## 题目

`cases/` 下每个文件对应一个类别。检查项的写法见 `grade.py` 开头的说明，标准答案函数见 `truth.py`。
