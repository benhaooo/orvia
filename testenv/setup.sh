#!/usr/bin/env bash
# 在测试服务器上首次部署：生成 .env（随机密码），启动全部系统，并用 tailscale 签发的证书给每个系统一个 https 地址。
# 用法：PUBLIC_HOST=<机器的 tailnet 域名> ./setup.sh
set -euo pipefail
cd "$(dirname "$0")"
: "${PUBLIC_HOST:?需要 PUBLIC_HOST}"

if [ ! -f .env ]; then
  r() { openssl rand -hex "${1:-16}"; }
  cat > .env <<EOF
PUBLIC_HOST=$PUBLIC_HOST
PG_PASSWORD=$(r)
APP_DB_PASSWORD=$(r)
KC_ADMIN_PASSWORD=$(r 12)
OUTLINE_SECRET_KEY=$(r 32)
OUTLINE_UTILS_SECRET=$(r 32)
OUTLINE_OIDC_SECRET=$(r)
GITEA_OIDC_SECRET=$(r)
ORVIA_OIDC_SECRET=$(r)
ODOO_ADMIN_PASSWORD=$(r 12)
ODOO_AI_PASSWORD=$(r 12)
# 全体员工在各系统里的初始密码（测试用）
EMPLOYEE_PASSWORD=Qx-$(r 6)
EOF
  chmod 600 .env
fi
mkdir -p mm-import && chmod 777 mm-import
# 模拟内网 DNS：Orvia 通过内网域名访问 MCP 服务
grep -q 'qingxiu.internal' /etc/hosts || echo "127.0.0.1 erp-mcp.qingxiu.internal im-mcp.qingxiu.internal" | sudo tee -a /etc/hosts >/dev/null
grep -q '^TAILNET_IP=' .env || echo "TAILNET_IP=$(tailscale ip -4)" >> .env

mkdir -p certs
sudo tailscale cert --cert-file certs/tls.crt --key-file certs/tls.key "$PUBLIC_HOST"
sudo chmod 644 certs/tls.key
sudo docker compose up -d
