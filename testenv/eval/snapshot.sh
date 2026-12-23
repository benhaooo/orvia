#!/usr/bin/env bash
# 给业务系统的数据拍快照或还原，让每轮评测从同一份数据开始。在测试服务器的 testenv 目录运行：
#   eval/snapshot.sh save      拍快照（数据库复制成 <库名>_snap 模板库，文件卷打包到 snapshots/）
#   eval/snapshot.sh restore   还原到快照
# Keycloak 不在其中：评测不会改动账号，还原它反而会让员工的登录会话全部失效。
# Orvia 只保存和还原员工的连接器令牌（connector_tokens）：令牌要和知识库、代码托管里的授权记录一起回到同一时刻，
# 否则还原后 Orvia 手里的令牌对方已不认识。Orvia 的其他数据不动，评测靠每题新开会话互不影响。
set -euo pipefail
cd "$(dirname "$0")/.."

DBS=(qingxiu outline mattermost gitea)
VOLUMES=(odoo outline mattermost gitea)
APPS=(odoo-mcp im-mcp gitea-mcp odoo outline mattermost gitea)
SNAP=snapshots

dc() { sudo docker compose "$@"; }
orvia_sql() { sudo docker exec -i orvia-pg psql -U orvia -d orvia -v ON_ERROR_STOP=1 -qX "$@"; }
sql() { dc exec -T pg psql -U postgres -v ON_ERROR_STOP=1 -qtAc "$1"; }
owner() { sql "select pg_get_userbyid(datdba) from pg_database where datname = '$1'"; }
kick() { sql "select pg_terminate_backend(pid) from pg_stat_activity where datname = '$1' and pid <> pg_backend_pid()" >/dev/null; }
project=$(dc config --format json | python3 -c 'import json,sys; print(json.load(sys.stdin)["name"])')

# 各服务重启后容器地址可能变化，而 nginx 只在启动时解析一次上游地址，所以每次都重启网关，并经网关检查。
start_apps() {
  dc start "${APPS[@]}"
  dc restart gateway
  wait_up
}

# gitea-mcp 未带令牌时返回 401，只要网关能转发过去（不是 502/504）就算通。
reachable() {
  local code
  code=$(curl -s -o /dev/null -m 5 -w '%{http_code}' "$1")
  [ "$code" != 000 ] && [ "$code" != 502 ] && [ "$code" != 504 ]
}

wait_up() {
  local host
  host=$(grep '^PUBLIC_HOST=' .env | cut -d= -f2)
  for _ in $(seq 1 90); do
    if curl -sf -o /dev/null http://127.0.0.1:18069/web/login &&
       curl -sf -o /dev/null http://127.0.0.1:13000/_health &&
       curl -sf -o /dev/null http://127.0.0.1:18065/api/v4/system/ping &&
       curl -sf -o /dev/null http://127.0.0.1:13001/api/healthz &&
       curl -sf -o /dev/null "https://$host:7444/_health" &&
       curl -sf -o /dev/null "https://$host:7447/api/healthz" &&
       reachable "https://$host:7448/mcp"; then
      echo "services are up"; return 0
    fi
    sleep 2
  done
  echo "services did not come back within 3 minutes" >&2; return 1
}

case "${1:-}" in
save)
  dc stop "${APPS[@]}"
  for db in "${DBS[@]}"; do
    kick "$db"
    sql "drop database if exists ${db}_snap"
    sql "create database ${db}_snap template $db owner $(owner "$db")"
  done
  mkdir -p "$SNAP"
  for v in "${VOLUMES[@]}"; do
    sudo tar -C "/var/lib/docker/volumes/${project}_${v}/_data" -czf "$SNAP/$v.tgz" .
  done
  sudo docker exec orvia-pg pg_dump -U orvia -d orvia --data-only -t connector_tokens | sudo tee "$SNAP/orvia_connector_tokens.sql" >/dev/null
  sudo chmod 600 "$SNAP/orvia_connector_tokens.sql"
  date -u +%FT%TZ | sudo tee "$SNAP/taken_at" >/dev/null
  start_apps
  ;;
restore)
  for db in "${DBS[@]}"; do
    [ -n "$(sql "select 1 from pg_database where datname = '${db}_snap'")" ] || { echo "no snapshot for $db; run save first" >&2; exit 1; }
  done
  dc stop "${APPS[@]}"
  for db in "${DBS[@]}"; do
    o=$(owner "$db")
    kick "$db"
    sql "drop database $db"
    sql "create database $db template ${db}_snap owner $o"
  done
  for v in "${VOLUMES[@]}"; do
    d="/var/lib/docker/volumes/${project}_${v}/_data"
    sudo find "$d" -mindepth 1 -delete
    sudo tar -C "$d" -xzf "$SNAP/$v.tgz"
  done
  { echo "begin; truncate connector_tokens;"; sudo cat "$SNAP/orvia_connector_tokens.sql"; echo "commit;"; } | orvia_sql >/dev/null
  # Outline 把会话和任务队列放在 Redis，还原数据库后清掉，避免引用已不存在的记录。
  dc exec -T redis redis-cli flushall >/dev/null
  start_apps
  ;;
*)
  echo "usage: $0 save|restore" >&2; exit 2 ;;
esac
