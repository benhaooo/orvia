"""用 IT 经理（系统管理员）的个人令牌创建 AI 机器人并生成令牌，写入 .env。"""
import json, subprocess, sys
import requests
sys.path.insert(0, "/opt/testenv/seed")
from common import ROOT
from people import who
it = who("IT:IT 经理")["login"]
out = subprocess.run(["sudo", "docker", "compose", "exec", "-T", "mattermost", "mmctl", "--local", "token", "generate", it, "seed-bot", "--json"], cwd=ROOT, capture_output=True, text=True).stdout
tok = json.JSONDecoder().raw_decode(out[out.index("{"):])[0]["token"]
B = "http://127.0.0.1:18065/api/v4"
h = {"Authorization": f"Bearer {tok}"}
r = requests.post(f"{B}/bots", headers=h, json={"username": "ai-assistant", "display_name": "AI 助手", "description": "Orvia 智能助手接入用"})
bot = r.json() if r.status_code < 300 else requests.get(f"{B}/users/username/ai-assistant", headers=h).json()
uid = bot.get("user_id") or bot.get("id")
team = requests.get(f"{B}/teams/name/qingxiu", headers=h).json()["id"]
requests.post(f"{B}/teams/{team}/members", headers=h, json={"team_id": team, "user_id": uid})
# IT 的常规做法：机器人加入全部公开频道，不加私有频道
for ch in requests.get(f"{B}/teams/{team}/channels?per_page=200", headers=h).json():
    if ch["type"] == "O":
        requests.post(f"{B}/channels/{ch['id']}/members", headers=h, json={"user_id": uid})
t = requests.post(f"{B}/users/{uid}/tokens", headers=h, json={"description": "orvia-mcp"}).json()["token"]
env = (ROOT / ".env").read_text()
env = "\n".join(l for l in env.splitlines() if not l.startswith("MM_BOT_TOKEN=")) + f"\nMM_BOT_TOKEN={t}\n"
(ROOT / ".env").write_text(env)
print("bot", uid, "token saved")
