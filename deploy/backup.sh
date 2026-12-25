#!/bin/sh
# 在 backup 容器里运行：把数据库存成 /backups/orvia-<版本>-<时间>.dump，并删除 14 天前的备份。
set -eu
file="/backups/orvia-$ORVIA_VERSION-$(date +%Y%m%d-%H%M%S).dump"
# 写完再改名，中途失败不会留下看似完整的备份。
pg_dump --format=custom --file="$file.part" orvia
mv "$file.part" "$file"
find /backups -name 'orvia-*.dump*' -mtime +14 -delete
echo "${file#/}"
