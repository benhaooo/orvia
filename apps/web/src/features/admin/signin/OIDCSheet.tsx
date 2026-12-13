import { useState } from "react";

import { Button, CopyButton, Field, Input, Sheet, Switch, confirmDialog, toast } from "@/ui";

import { useDeleteProvider, useSaveProvider } from "../api";
import type { Provider } from "./types";

/** 配置 OIDC 身份源。新建时默认保存为启用状态；编辑时保持原有开关状态不变（启停由列表页控制）。 */
export function OIDCSheet({
  provider: p,
  redirectUrl,
  open,
  onOpenChange,
}: {
  provider?: Provider;
  redirectUrl: string;
  open: boolean;
  onOpenChange: (o: boolean) => void;
}) {
  const [name, setName] = useState(p?.name ?? "使用企业账号登录");
  const [issuer, setIssuer] = useState(p?.issuer ?? "");
  const [clientId, setClientId] = useState(p?.clientId ?? "");
  const [secret, setSecret] = useState("");
  const [scopes, setScopes] = useState(p?.scopes ?? "openid profile email");
  const [autoCreate, setAutoCreate] = useState(p?.autoCreate ?? true);
  const [domains, setDomains] = useState((p?.allowedDomains ?? []).join(", "));
  const save = useSaveProvider();
  const remove = useDeleteProvider();

  function submit() {
    save.mutate(
      {
        id: p?.id,
        name: name.trim(),
        issuer: issuer.trim(),
        clientId: clientId.trim(),
        clientSecret: secret.trim() || undefined,
        scopes,
        enabled: p?.enabled ?? true,
        autoCreate,
        allowedDomains: domains.split(/[\s,，;；]+/).filter(Boolean),
      },
      {
        onSuccess: () => {
          toast(p ? "已保存" : "已启用单点登录");
          onOpenChange(false);
        },
      },
    );
  }

  async function del() {
    if (!p) return;
    const ok = await confirmDialog({
      title: "删除单点登录？",
      body: "登录页不再显示这个按钮，成员和身份源账号的关联也会删除。只用单点登录的成员，需要另外给他们设置账号密码。",
      confirmLabel: "删除",
      danger: true,
    });
    if (!ok) return;
    remove.mutate(p.id, {
      onSuccess: () => {
        toast("已删除");
        onOpenChange(false);
      },
      onError: (e) => toast(e.message, "error"),
    });
  }

  return (
    <Sheet
      open={open}
      onOpenChange={onOpenChange}
      title="单点登录（OIDC）"
      description="对接企业的统一身份平台，例如 Keycloak、Authing、Okta、Azure AD"
      footer={
        <>
          {p && (
            <Button
              variant="danger"
              className="mr-auto"
              loading={remove.isPending}
              onClick={() => void del()}
            >
              删除
            </Button>
          )}
          <Button onClick={() => onOpenChange(false)}>取消</Button>
          <Button
            variant="primary"
            loading={save.isPending}
            disabled={!name.trim() || !issuer.trim() || !clientId.trim()}
            onClick={submit}
          >
            {p ? "保存" : "保存并启用"}
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        <Field label="登录按钮文字" hint="显示在登录页上">
          <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={20} />
        </Field>

        <div>
          <span className="mb-1.5 block text-[13px] font-medium">回调地址</span>
          <div className="flex items-center gap-2 rounded-xl bg-sunken py-1.5 pr-1.5 pl-3.5">
            <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{redirectUrl}</span>
            <CopyButton value={redirectUrl} label="复制" />
          </div>
          <span className="mt-1 block text-xs text-faint">
            先在身份源里新建一个客户端，把这个地址填成它的 Redirect URI
          </span>
        </div>
        <Field
          label="Issuer"
          hint="身份源的地址，保存时会读取它的 /.well-known/openid-configuration"
        >
          <Input
            value={issuer}
            onChange={(e) => setIssuer(e.target.value)}
            placeholder="https://id.example.com/realms/acme"
            className="font-mono"
            spellCheck={false}
          />
        </Field>
        <Field label="Client ID">
          <Input
            value={clientId}
            onChange={(e) => setClientId(e.target.value)}
            className="font-mono"
            spellCheck={false}
            autoComplete="off"
          />
        </Field>
        <Field
          label="Client Secret"
          hint={p?.hasSecret ? "已保存（加密存储），留空表示不修改" : "加密后保存"}
        >
          <Input
            type="password"
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
            placeholder={p?.hasSecret ? "••••••••••••" : ""}
            className="font-mono"
            autoComplete="off"
          />
        </Field>
        <Field label="Scopes">
          <Input
            value={scopes}
            onChange={(e) => setScopes(e.target.value)}
            className="font-mono"
            spellCheck={false}
          />
        </Field>

        <div className="space-y-4 border-t border-line pt-5">
          <div className="flex items-start gap-3">
            <div className="min-w-0 flex-1">
              <div className="text-[14px] font-medium">第一次登录时自动加入企业</div>
              <div className="mt-1 text-[12.5px] leading-relaxed text-muted">
                关闭后，只有成员列表里已有的人能登录。按邮箱认出已有成员时，只认身份源确认过的邮箱（email_verified）。
              </div>
            </div>
            <Switch
              label="第一次登录时自动加入企业"
              checked={autoCreate}
              onChange={setAutoCreate}
            />
          </div>
          {autoCreate && (
            <Field label="只允许这些邮箱域名" hint="多个用逗号分隔，留空表示不限制">
              <Input
                value={domains}
                onChange={(e) => setDomains(e.target.value)}
                placeholder="example.com"
                className="font-mono"
                spellCheck={false}
              />
            </Field>
          )}
        </div>
        {save.error && <p className="text-[13px] text-bad">{save.error.message}</p>}
      </div>
    </Sheet>
  );
}
