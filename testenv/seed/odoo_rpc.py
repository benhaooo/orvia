import xmlrpc.client

from common import env

E = env()
URL = "http://127.0.0.1:18069"
DB = "qingxiu"


class Odoo:
    def __init__(self, login="admin", password=None, lang="zh_CN"):
        self.password = password or E["ODOO_ADMIN_PASSWORD"]
        common = xmlrpc.client.ServerProxy(f"{URL}/xmlrpc/2/common", allow_none=True)
        self.uid = common.authenticate(DB, login, self.password, {})
        if not self.uid:
            raise RuntimeError(f"odoo login failed for {login}")
        self.models = xmlrpc.client.ServerProxy(f"{URL}/xmlrpc/2/object", allow_none=True)
        self.ctx = {"lang": lang, "tz": "Asia/Shanghai", "tracking_disable": False}

    def call(self, model, method, *args, ctx=None, **kw):
        if ctx is not None or "context" not in kw:
            kw["context"] = {**self.ctx, **(ctx or {})}
        try:
            return self.models.execute_kw(DB, self.uid, self.password, model, method, list(args), kw)
        except xmlrpc.client.Fault as e:
            last = [l for l in e.faultString.strip().splitlines() if l.strip()][-1]
            # 方法返回 None 时 Odoo 的 XML-RPC 序列化失败，但方法本身已执行并提交
            if "cannot marshal None" in last:
                return None
            raise RuntimeError(f"{model}.{method}: {last}") from None

    def search(self, model, domain, **kw):
        return self.call(model, "search", domain, **kw)

    def read(self, model, domain, fields, **kw):
        return self.call(model, "search_read", domain, fields=fields, **kw)

    def create(self, model, vals, ctx=None):
        return self.call(model, "create", vals, ctx=ctx)

    def write(self, model, ids, vals, ctx=None):
        return self.call(model, "write", ids if isinstance(ids, list) else [ids], vals, ctx=ctx)

    def ref(self, xmlid):
        mod, name = xmlid.split(".")
        r = self.read("ir.model.data", [("module", "=", mod), ("name", "=", name)], ["res_id"])
        return r[0]["res_id"] if r else None

    def one(self, model, domain):
        ids = self.search(model, domain, limit=1)
        return ids[0] if ids else None
