"""只更新 Orvia 客户端的回调地址（重跑 keycloak.py 会重建域、改变用户 ID）。"""
import requests
from keycloak import KC, ORVIA_URL, REALM, admin_token, call, s

admin_token()
c = call("GET", f"/{REALM}/clients?clientId=orvia").json()[0]
c["redirectUris"] = [f"{ORVIA_URL}/api/auth/oidc/callback"]
call("PUT", f"/{REALM}/clients/{c['id']}", json=c)
print("orvia redirect", c["redirectUris"])
