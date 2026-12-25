import { useState, type ReactNode } from "react";

import { linkClick } from "@/app/router";
import { FEISHU_BLUE, FeishuGlyph } from "@/features/auth";
import { Button, Card, Field, Input, Loading, Switch, cx, toast } from "@/ui";
import { Building, Chevron, Lock } from "@/ui/icons";

import { useSaveProvider, useSaveSignInSettings, useSignInSettings } from "../api";
import { Page } from "../Page";
import { OIDCSheet } from "./OIDCSheet";
import type { Provider, SignInSettings, SignInSettingsInput } from "./types";

/** 按实际登录页的展示顺序排列，每行对应一种登录方式。 */
export function SignIn() {
  const { data } = useSignInSettings();
  return (
    <Page title="登录方式" desc="员工在登录页上看到的登录方式，从上到下：">
      {!data ? <Loading /> : <Body data={data} />}
    </Page>
  );
}

function Body({ data }: { data: SignInSettings }) {
  const settings = useSaveSignInSettings();
  const saveProvider = useSaveProvider();
  const [sheet, setSheet] = useState(false);
  // 每次打开抽屉时递增 key 以重新挂载，确保表单初始状态与已保存配置一致。
  const [sheetKey, setSheetKey] = useState(0);
  const openSheet = () => {
    setSheetKey((k) => k + 1);
    setSheet(true);
  };
  const { oidc } = data;
  const sso = (oidc?.enabled ? 1 : 0) + (data.feishu ? 1 : 0);

  function update(patch: Partial<SignInSettingsInput>, done?: string) {
    settings.mutate(
      {
        company: data.company,
        memberPassword: data.memberPassword,
        autoRedirect: data.autoRedirect,
        autoJoin: data.autoJoin,
        allowedDomains: data.allowedDomains,
        ...patch,
      },
      { onSuccess: () => done && toast(done), onError: (e) => toast(e.message, "error") },
    );
  }

  function setOIDCEnabled(p: Provider, enabled: boolean) {
    const { name, issuer, clientId, scopes } = p;
    saveProvider.mutate(
      { name, issuer, clientId, scopes, enabled },
      { onError: (e) => toast(e.message, "error") },
    );
  }

  return (
    <div className="max-w-3xl space-y-5">
      <Card className="divide-y divide-line">
        <Row
          mark={
            <Mark className="bg-sunken text-muted">
              <Building className="h-5 w-5" />
            </Mark>
          }
          title="单点登录（OIDC）"
          status={
            !oidc ? (
              "未配置 · 对接企业的统一身份平台"
            ) : (
              <>
                {oidc.enabled ? "已启用" : "已停用"} · 按钮「{oidc.name}」 ·{" "}
                <span className="font-mono text-[12px]">{host(oidc.issuer)}</span>
              </>
            )
          }
          on={oidc?.enabled}
        >
          {oidc ? (
            <>
              <Button size="sm" variant="ghost" onClick={openSheet}>
                设置
              </Button>
              <Switch
                label="启用单点登录"
                checked={oidc.enabled}
                disabled={saveProvider.isPending}
                onChange={(v) => setOIDCEnabled(oidc, v)}
              />
            </>
          ) : (
            <Button size="sm" onClick={openSheet}>
              配置
            </Button>
          )}
        </Row>

        <Row
          mark={
            <Mark
              className="bg-white shadow-[inset_0_0_0_1px_rgb(128_128_128/0.2)]"
              style={{ color: FEISHU_BLUE }}
            >
              <svg viewBox="0 0 48 48" className="h-[22px] w-[22px]" aria-hidden>
                <FeishuGlyph />
              </svg>
            </Mark>
          }
          title="飞书"
          status={
            data.feishu
              ? "已启用 · 按钮「使用飞书登录」"
              : "未接入 · 接入飞书应用后自动出现在登录页"
          }
          on={data.feishu}
        >
          <a
            href="/admin/integrations/feishu"
            onClick={linkClick("/admin/integrations/feishu")}
            className="flex items-center gap-0.5 rounded-lg px-2.5 py-1.5 text-[13px] text-muted hover:bg-hover hover:text-fg"
          >
            {data.feishu ? "去「接入」管理" : "去接入"}
            <Chevron className="h-3.5 w-3.5" />
          </a>
        </Row>

        <Row
          mark={
            <Mark className="bg-sunken text-muted">
              <Lock className="h-5 w-5" />
            </Mark>
          }
          title="账号密码"
          status={
            data.memberPassword
              ? "管理员和成员都可以用 · 账号在「成员」里设置"
              : "只有管理员可以用 · 单点登录出问题时用它进后台"
          }
          on
        >
          <label className="flex items-center gap-2.5 text-[13px] text-muted">
            成员也可以用
            <Switch
              label="成员也可以用账号密码登录"
              checked={data.memberPassword}
              disabled={settings.isPending}
              onChange={(v) => update({ memberPassword: v })}
            />
          </label>
        </Row>
      </Card>

      <Joining
        autoJoin={data.autoJoin}
        allowedDomains={data.allowedDomains}
        saving={settings.isPending}
        onToggle={(autoJoin) => update({ autoJoin })}
        onSaveDomains={(allowedDomains) => update({ allowedDomains }, "已保存")}
      />

      <Card>
        <Row
          title="直接跳转到单点登录"
          status={
            sso === 1 ? (
              <>
                打开登录页直接跳到「{oidc?.enabled ? oidc.name : "使用飞书登录"}
                」。需要账号密码时打开 <span className="font-mono text-[12px]">/login?local=1</span>
              </>
            ) : (
              <span className={cx(data.autoRedirect && "text-warn")}>
                只有一种单点登录（OIDC 或飞书）时才能用，现在有 {sso} 种
                {data.autoRedirect && "，不会跳转"}
              </span>
            )
          }
        >
          <Switch
            label="直接跳转到单点登录"
            checked={data.autoRedirect}
            // 随时允许关闭；仅在满足唯一单点登录条件（即开启后能实际生效）时才允许打开。
            disabled={settings.isPending || (sso !== 1 && !data.autoRedirect)}
            onChange={(v) => update({ autoRedirect: v })}
          />
        </Row>
      </Card>

      <Company
        value={data.company}
        saving={settings.isPending}
        onSave={(company) => update({ company }, "已保存")}
      />

      <OIDCSheet
        key={sheetKey}
        provider={oidc}
        redirectUrl={data.redirectUrl}
        open={sheet}
        onOpenChange={setSheet}
      />
    </div>
  );
}

function Joining({
  autoJoin,
  allowedDomains,
  saving,
  onToggle,
  onSaveDomains,
}: {
  autoJoin: boolean;
  allowedDomains: string[];
  saving: boolean;
  onToggle: (v: boolean) => void;
  onSaveDomains: (domains: string[]) => void;
}) {
  return (
    <section>
      <h2 className="text-[14.5px] font-semibold">谁可以加入</h2>
      <p className="mt-1 text-[13px] text-muted">
        单点登录、飞书网页登录、给飞书机器人发消息都按这条规则；已有成员不受影响。
      </p>
      <Card className="mt-2.5 divide-y divide-line">
        <Row
          title="自动加入"
          status="关闭后，只有成员列表里已有的人能登录或找机器人。单点登录按邮箱认出已有成员时，只认身份源验证过的邮箱。"
        >
          <Switch label="自动加入" checked={autoJoin} disabled={saving} onChange={onToggle} />
        </Row>
        {autoJoin && (
          <AllowedDomains
            key={allowedDomains.join(",")}
            value={allowedDomains}
            saving={saving}
            onSave={onSaveDomains}
          />
        )}
      </Card>
    </section>
  );
}

function AllowedDomains({
  value,
  saving,
  onSave,
}: {
  value: string[];
  saving: boolean;
  onSave: (domains: string[]) => void;
}) {
  const [draft, setDraft] = useState(value.join(", "));
  const parsed = draft.split(/[\s,，;；]+/).filter(Boolean);
  const changed = parsed.join(",") !== value.join(",");
  return (
    <div className="px-5 py-4">
      <Field label="允许的邮箱域名" hint="多个用逗号分隔，留空表示不限制">
        <div className="flex items-center gap-2">
          <Input
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="example.com"
            className="font-mono"
            spellCheck={false}
          />
          <Button
            size="sm"
            disabled={!changed}
            loading={saving && changed}
            onClick={() => onSave(parsed)}
          >
            保存
          </Button>
        </div>
      </Field>
      {parsed.length > 0 && (
        <p className="mt-2.5 text-[12.5px] leading-relaxed text-muted">
          飞书不提供验证过的邮箱，设了域名后飞书不能自动建成员。已有账号的员工需先登录网页，在个人页面关联飞书后才能用飞书登录或找机器人。
        </p>
      )}
    </div>
  );
}

function Company({
  value,
  saving,
  onSave,
}: {
  value: string;
  saving: boolean;
  onSave: (v: string) => void;
}) {
  const [v, setV] = useState(value);
  const changed = v.trim() !== "" && v.trim() !== value;
  return (
    <Card>
      <Row title="企业名称" status="显示在登录页上">
        <Input
          value={v}
          onChange={(e) => setV(e.target.value)}
          maxLength={50}
          className="w-48"
          aria-label="企业名称"
        />
        <Button
          size="sm"
          disabled={!changed}
          loading={saving && changed}
          onClick={() => onSave(v.trim())}
        >
          保存
        </Button>
      </Row>
    </Card>
  );
}

function Row({
  mark,
  title,
  status,
  on,
  children,
}: {
  mark?: ReactNode;
  title: string;
  status: ReactNode;
  on?: boolean;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-3 px-5 py-4">
      {mark}
      <div className="min-w-[200px] flex-1">
        <div className="flex items-center gap-2 text-[14.5px] font-medium">
          {title}
          {on !== undefined && (
            <span className={cx("h-1.5 w-1.5 rounded-full", on ? "bg-ok" : "bg-line-strong")} />
          )}
        </div>
        <div className="mt-0.5 text-[13px] leading-relaxed text-muted">{status}</div>
      </div>
      <div className="flex items-center gap-2">{children}</div>
    </div>
  );
}

function Mark({
  className,
  style,
  children,
}: {
  className: string;
  style?: React.CSSProperties;
  children: ReactNode;
}) {
  return (
    <span
      className={cx("grid h-10 w-10 shrink-0 place-items-center rounded-xl", className)}
      style={style}
    >
      {children}
    </span>
  );
}

function host(url: string) {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}
