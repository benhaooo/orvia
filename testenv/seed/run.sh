#!/usr/bin/env bash
# 按顺序导入全部数据。前一步的输出（out/*.json）是后一步的输入。
set -euo pipefail
cd "$(dirname "$0")/.."
UV=${UV:-uv}
py() { "$UV" run -q --with requests --with pypinyin python "$@"; }

mkdir -p out
py seed/company.py > out/company.json
py seed/keycloak.py
# 建 ERP 库（中文界面），之后用接口装模块、导数据
set -a; . ./.env; set +a
sudo docker compose stop odoo
sudo docker compose run --rm -T odoo odoo -d qingxiu -i base --without-demo=all --load-language=zh_CN --stop-after-init --db_host pg --db_user odoo --db_password "$APP_DB_PASSWORD"
sudo docker compose start odoo
py seed/odoo_base.py
py seed/odoo_flow.py run
py seed/odoo_extra.py crm hr expenses contracts projects tickets
py seed/odoo_ka_deal.py
py seed/odoo_dates.py
py seed/odoo_service_user.py
py seed/mattermost.py base
py seed/mattermost.py posts
py seed/mm_bot.py
py seed/outline.py
py seed/gitea.py
sudo docker compose up -d odoo-mcp im-mcp
