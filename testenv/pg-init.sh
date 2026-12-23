#!/bin/sh
# 首次启动时为每个系统建库建角色。odoo 自己建库，只给 CREATEDB。
set -e
for app in keycloak outline mattermost gitea; do
  psql -v ON_ERROR_STOP=1 -U postgres -c "create role $app login password '$APP_DB_PASSWORD'" -c "create database $app owner $app"
done
psql -v ON_ERROR_STOP=1 -U postgres -c "create role odoo login createdb password '$APP_DB_PASSWORD'"
