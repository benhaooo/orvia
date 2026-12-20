"""在 Keycloak 建「qingxiu」域：部门树、员工、各系统的登录客户端。重复运行会删掉重建。

uv run --with requests python seed/keycloak.py
"""

import requests

from common import company, env

E = env()
KC = "http://127.0.0.1:18080"
REALM = "qingxiu"
ORVIA_URL = E.get("ORVIA_PUBLIC_URL", f"https://{E['PUBLIC_HOST']}:7449")
HOST = E["PUBLIC_HOST"]

s = requests.Session()


def admin_token():
    r = requests.post(f"{KC}/realms/master/protocol/openid-connect/token", data={
        "grant_type": "password", "client_id": "admin-cli", "username": "admin", "password": E["KC_ADMIN_PASSWORD"]})
    r.raise_for_status()
    s.headers["Authorization"] = "Bearer " + r.json()["access_token"]


def call(method, path, **kw):
    r = s.request(method, f"{KC}/admin/realms{path}", **kw)
    if r.status_code >= 400:
        raise RuntimeError(f"{method} {path}: {r.status_code} {r.text[:300]}")
    return r


def client(client_id, name, secret, redirects, web_origins=None):
    return {
        "clientId": client_id, "name": name, "enabled": True, "protocol": "openid-connect",
        "publicClient": False, "secret": secret, "standardFlowEnabled": True, "directAccessGrantsEnabled": False,
        "redirectUris": redirects, "webOrigins": web_origins or ["+"],
        "attributes": {"post.logout.redirect.uris": "+", "pkce.code.challenge.method": ""},
    }


def main():
    data = company()
    admin_token()
    if s.get(f"{KC}/admin/realms/{REALM}").status_code == 200:
        call("DELETE", f"/{REALM}")
    call("POST", "", json={
        "realm": REALM, "displayName": "青岫统一登录", "displayNameHtml": "<b>青岫</b> 统一登录",
        "enabled": True, "internationalizationEnabled": True, "supportedLocales": ["zh-CN", "en"], "defaultLocale": "zh-CN",
        "loginWithEmailAllowed": True, "duplicateEmailsAllowed": False, "resetPasswordAllowed": True, "rememberMe": True,
        "registrationAllowed": False, "bruteForceProtected": True, "ssoSessionIdleTimeout": 8 * 3600, "ssoSessionMaxLifespan": 10 * 3600,
        "accessTokenLifespan": 900,
        "passwordPolicy": "length(10) and notUsername",
        # 用户档案：企业员工的常见属性
        "attributes": {"userProfileEnabled": "true"},
    })
    # 自定义用户属性需要在 user profile 里声明，否则会被丢弃
    prof = call("GET", f"/{REALM}/users/profile").json()
    for name, label in [("employee_no", "工号"), ("title", "职位"), ("department", "部门"), ("office", "办公地"),
                        ("manager", "直属上级工号"), ("phone", "手机"), ("employment_type", "用工类型"), ("en_name", "英文名"), ("display_name", "显示名")]:
        prof["attributes"].append({"name": name, "displayName": label, "permissions": {"view": ["admin", "user"], "edit": ["admin"]}, "multivalued": False})
    prof["unmanagedAttributePolicy"] = "ADMIN_VIEW"
    call("PUT", f"/{REALM}/users/profile", json=prof)

    # 部门树作为组
    depts = {d["code"]: d for d in data["departments"]}
    group_id = {}
    for d in data["departments"]:
        body = {"name": d["name"], "attributes": {"code": [d["code"]]}}
        if d["parent"]:
            r = call("POST", f"/{REALM}/groups/{group_id[d['parent']]}/children", json=body)
        else:
            r = call("POST", f"/{REALM}/groups", json=body)
        group_id[d["code"]] = r.headers["Location"].rsplit("/", 1)[1]

    # 部门全路径与组信息放进 token，供接入的系统使用
    scope = {
        "name": "org", "protocol": "openid-connect", "attributes": {"include.in.token.scope": "true", "display.on.consent.screen": "false"},
        "protocolMappers": [
            {"name": "groups", "protocol": "openid-connect", "protocolMapper": "oidc-group-membership-mapper",
             "config": {"claim.name": "groups", "full.path": "true", "id.token.claim": "true", "access.token.claim": "true", "userinfo.token.claim": "true"}},
        ] + [
            {"name": a, "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper",
             "config": {"user.attribute": a, "claim.name": a, "jsonType.label": "String", "id.token.claim": "true", "access.token.claim": "true", "userinfo.token.claim": "true"}}
            for a in ("employee_no", "title", "department", "phone")
        ],
    }
    r = call("POST", f"/{REALM}/client-scopes", json=scope)
    call("PUT", f"/{REALM}/default-default-client-scopes/{r.headers['Location'].rsplit('/', 1)[1]}")

    # Keycloak 默认把 name 声明拼成「名 姓」（例如「伟 王」）；中文企业的 IT 一般改成直接取全名
    profile = next(x for x in call("GET", f"/{REALM}/client-scopes").json() if x["name"] == "profile")
    for m in profile.get("protocolMappers", []):
        if m["name"] == "full name":
            call("DELETE", f"/{REALM}/client-scopes/{profile['id']}/protocol-mappers/models/{m['id']}")
    call("POST", f"/{REALM}/client-scopes/{profile['id']}/protocol-mappers/models", json={
        "name": "full name", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper",
        "config": {"user.attribute": "display_name", "claim.name": "name", "jsonType.label": "String", "id.token.claim": "true", "access.token.claim": "true", "userinfo.token.claim": "true"}})

    for c in [
        client("orvia", "Orvia 智能助手", E["ORVIA_OIDC_SECRET"], [f"{ORVIA_URL}/api/auth/oidc/callback"]),
        client("outline", "知识库", E["OUTLINE_OIDC_SECRET"], [f"https://{HOST}:7444/auth/oidc.callback"]),
        client("gitea", "代码托管", E["GITEA_OIDC_SECRET"], [f"https://{HOST}:7447/user/oauth2/qingxiu/callback"]),
    ]:
        call("POST", f"/{REALM}/clients", json=c)

    by_no = {p["no"]: p for p in data["people"]}
    for p in data["people"]:
        attrs = {
            "employee_no": [p["no"]], "title": [p["title"]], "department": [depts[p["dept"]]["name"]],
            "office": [p["office_name"]], "phone": [p["phone"]], "employment_type": [p["employment"]],
            "display_name": [p["name"]],
        }
        if p.get("manager"):
            attrs["manager"] = [p["manager"]]
        if p.get("en_name"):
            attrs["en_name"] = [p["en_name"]]
        user = {
            "username": p["login"], "email": p["email"], "firstName": p["name"][1:], "lastName": p["name"][0],
            # 刚入职的试用期员工还没完成邮箱验证
            "emailVerified": p["employment"] != "试用", "enabled": p["status"] == "active",
            "attributes": attrs, "groups": [],
            "credentials": [{"type": "password", "value": E["EMPLOYEE_PASSWORD"], "temporary": False}],
        }
        r = call("POST", f"/{REALM}/users", json=user)
        uid = r.headers["Location"].rsplit("/", 1)[1]
        call("PUT", f"/{REALM}/users/{uid}/groups/{group_id[p['dept']]}")
    print(f"realm {REALM}: {len(data['people'])} users, {len(group_id)} groups; managers sample:",
          by_no[data["people"][1]["manager"]]["name"])


if __name__ == "__main__":
    main()
