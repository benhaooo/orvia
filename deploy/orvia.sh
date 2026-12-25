#!/usr/bin/env bash
# Orvia 部署工具，说明见 https://github.com/benhaooo/orvia/blob/main/docs/deployment.md
#
#   ./orvia.sh install https://ai.example.com   首次安装；企业有自己的网关时，在后面加 --no-caddy
#   ./orvia.sh install                          改了 .env 之后，让改动生效
#   ./orvia.sh upgrade v1.2.0                   升级（先自动备份）
#   ./orvia.sh backup                           立即备份
#   ./orvia.sh restore backups/xxx.dump         恢复备份，并换回备份时的版本
set -euo pipefail
cd "$(dirname "$0")"

say() { printf '\n==> %s\n' "$*"; }
die() { printf '\n错误：%s\n' "$*" >&2; exit 1; }
confirm() { read -r -p "$1 输入 yes 继续：" answer; [ "$answer" = yes ] || die "已取消。"; }

setting() { sed -n "s|^$1=||p" .env; }
set_setting() {
  sed "s|^$1=.*|$1=$2|" .env > .env.new
  cat .env.new > .env # 保留 .env 原来的权限
  rm .env.new
}
# caddy、postgres 等组件是否启用，由 .env 的 COMPOSE_PROFILES 决定。
enabled() { docker compose config --services | grep -x "$1" > /dev/null; }
fetch_image() {
  local image="ghcr.io/benhaooo/orvia:$1"
  docker image inspect "$image" > /dev/null 2>&1 || docker pull "$image" ||
    die "取不到镜像 ${image}。不能访问外网时，先用 docker load 导入离线镜像包。"
}
start() {
  local service
  # 从 COMPOSE_PROFILES 去掉的组件，Compose 不会停掉它的容器，会继续占用端口。数据卷保留。
  for service in caddy postgres backup; do
    enabled "$service" || docker compose --profile '*' rm --stop --force "$service"
  done
  check_ports
  docker compose up --detach --wait --wait-timeout 600 --remove-orphans || {
    docker compose logs --tail 20 orvia
    return 1
  }
}
# 端口被占用时，Caddy 会反复重启，看不出原因，所以启动前先查。
check_ports() {
  local url https=443 http
  enabled caddy && [ -z "$(docker compose ps --quiet --status running caddy)" ] || return 0
  url="$(setting PUBLIC_URL)"
  http="$(setting HTTP_PORT)"
  [[ ! "$url" =~ :([0-9]+)$ ]] || https="${BASH_REMATCH[1]}"
  ! listening "$https" || die "${https} 端口已被占用。企业有自己的网关时，运行 ./orvia.sh install --no-caddy；否则换一个端口：./orvia.sh install <带端口的网址>。"
  ! listening "$http" || die "${http} 端口已被占用。把 .env 里的 HTTP_PORT 改成空闲端口，再运行 ./orvia.sh install。"
}
listening() { (exec 3<> "/dev/tcp/127.0.0.1/$1") 2> /dev/null; }

install() {
  local arg url="" caddy=yes
  for arg in "$@"; do
    case "$arg" in
      https://*) url="${arg%/}" ;;
      --no-caddy) caddy=no ;;
      *) die "看不懂「${arg}」。网址要以 https:// 开头。" ;;
    esac
  done
  if [ ! -f .env ]; then
    [ -n "$url" ] || die "请写上员工访问的地址，例如：./orvia.sh install https://ai.example.com"
    (umask 077 && cp .env.example .env)
    set_setting SECRET_KEY "$(openssl rand -hex 32)"
    set_setting POSTGRES_PASSWORD "$(openssl rand -hex 24)"
  fi
  [ -z "$url" ] || set_setting PUBLIC_URL "$url"
  [ "$caddy" = yes ] || set_setting COMPOSE_PROFILES "$(setting COMPOSE_PROFILES | tr , '\n' | sed '/^caddy$/d' | paste -sd , -)"
  mkdir -p certs backups
  fetch_image "$(setting ORVIA_VERSION)"
  say "启动"
  start || die "没有启动成功，原因见上面的日志。改好 .env 后运行 ./orvia.sh install 重试。"
  say "Orvia 已启动：$(setting PUBLIC_URL)"
  echo "还没有管理员时，打开上面的网址创建，安装口令：$(docker compose exec -T orvia orvia setup-code)"
  echo "请把 .env 里的 SECRET_KEY 另存到别处，不要和备份放在一起。恢复备份时必须用同一个 SECRET_KEY。"
}

backup() {
  enabled postgres || die "你用的是自己的数据库，请在数据库一侧备份。"
  docker compose run --rm --no-deps -T backup sh /backup.sh
}

upgrade() {
  local to="${1:-}" from back saved
  [ -n "$to" ] || die "请写上新版本，例如：./orvia.sh upgrade v1.2.0"
  from="$(setting ORVIA_VERSION)"
  fetch_image "$to"
  enabled postgres || confirm "你用的是自己的数据库，请先在数据库一侧做好备份。"
  say "停止 ${from}（最多等 1 分钟，让正在写的回复写完）"
  docker compose stop orvia
  if enabled postgres; then
    say "备份"
    saved="$(backup)" || { start; die "备份失败，没有升级，已重新启动 ${from}。"; }
    echo "$saved"
    back="退回 ${from}：./orvia.sh restore $saved"
  else
    back="退回 ${from}：先在数据库一侧恢复备份，再把 .env 的 ORVIA_VERSION 改回 ${from}，然后运行 ./orvia.sh install"
  fi
  say "启动 $to"
  set_setting ORVIA_VERSION "$to"
  start || die "$to 没有启动成功，原因见上面的日志。$back"
  say "已升级到 ${to}。$back"
}

restore() {
  local file="${1:-}" version
  enabled postgres || die "你用的是自己的数据库，请在数据库一侧恢复。"
  [ -f "$file" ] || die "请写上备份文件，例如：./orvia.sh restore backups/xxx.dump"
  file="$(basename "$file")"
  [ -f "backups/$file" ] || die "请先把备份文件放进 backups/ 目录。"
  version="$(sed -nE 's/^orvia-(.+)-[0-9]{8}-[0-9]{6}\.dump$/\1/p' <<< "$file")"
  [ -n "$version" ] || die "从文件名看不出版本，文件名要保持 orvia-<版本>-<日期>-<时间>.dump。"
  fetch_image "$version"
  confirm "将恢复 $file 并换回 ${version}。这份备份之后的对话和设置都会丢失。"
  docker compose stop orvia
  docker compose up --detach --wait postgres
  say "备份当前数据，以防选错文件"
  backup
  say "恢复"
  # 先恢复到新库，成功后再替换，中途失败时原来的数据还在。
  docker compose run --rm --no-deps -T backup sh -euc '
    psql -qd postgres -c "drop database if exists orvia_restore" -c "create database orvia_restore"
    pg_restore --exit-on-error --no-owner --dbname=orvia_restore "/backups/$1"
    psql -qd postgres -c "drop database orvia with (force)" -c "alter database orvia_restore rename to orvia"
  ' sh "$file"
  set_setting ORVIA_VERSION "$version"
  start || die "没有启动成功，原因见上面的日志。"
  say "已恢复到 ${file}，当前版本 ${version}。"
}

case "${1:-}" in
  install) "$@" ;;
  upgrade | backup | restore) [ -f .env ] || die "还没有安装。"; "$@" ;;
  *) sed -n '2,9s/^# \{0,1\}//p' "$0" ;;
esac
