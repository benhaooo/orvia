import { useEffect, useState, type ReactNode } from "react";

import { Failed, cx } from "@/ui";
import { Building, ChevronDown, Logo, Spinner } from "@/ui/icons";

import { useSignInMethods } from "./api";
import { FEISHU_BLUE, FeishuGlyph } from "./FeishuLogo";
import { PasswordForm } from "./PasswordForm";
import { nextPath } from "./session";
import { SetupForm } from "./SetupForm";
import type { SignInMethod, SignInMethods } from "./types";

const TAGLINE = "让每个人，多一双手。";

export function Login() {
  const { data, error, refetch } = useSignInMethods();
  const params = new URLSearchParams(location.search);
  const local = params.has("local");
  const failure = params.get("error");
  // 仅在普通访问时自动跳转 SSO：刚退出登录时跳转会立刻重新登录，出错后跳转则会陷入死循环。
  const redirect =
    data?.autoRedirect && !local && !failure && !params.has("signedout") ? data.providers[0] : null;

  useEffect(() => {
    if (redirect) location.replace(startURL(redirect));
  }, [redirect]);

  if (error) {
    return (
      <Shell>
        <Failed error={error} onRetry={() => void refetch()} />
      </Shell>
    );
  }
  if (!data) {
    return (
      <Shell>
        <Spinner className="mx-auto h-5 w-5 text-faint" />
      </Shell>
    );
  }
  if (data.setup) {
    return (
      <Shell wide>
        <Heading eyebrow="首次使用" title="创建管理员" />
        <SetupForm />
      </Shell>
    );
  }
  return (
    <Shell>
      <Heading eyebrow={data.company} title={TAGLINE} />
      {failure && (
        <p className="mt-6 rounded-xl bg-bad/8 px-3.5 py-2.5 text-[13px] leading-relaxed text-bad">
          {failure}
        </p>
      )}
      {redirect ? (
        <div className="mt-10 space-y-5 text-center">
          <div className="flex items-center justify-center gap-2.5 text-sm text-muted">
            <Spinner className="h-4 w-4" />
            正在前往「{redirect.name}」
          </div>
          <a href="/login?local=1" className="inline-block text-[13px] text-faint hover:text-fg">
            账号密码登录
          </a>
        </div>
      ) : (
        <Methods data={data} expandPassword={local} />
      )}
    </Shell>
  );
}

function startURL(m: SignInMethod) {
  return `${m.url}?next=${encodeURIComponent(nextPath())}`;
}

/**
 * 优先展示 SSO / IM 登录，再展示密码表单；仅配置了单一外部登录方式时默认折叠密码表单
 * （保留供管理员在 SSO 故障时应急登录），未配置外部登录时则直接展示密码表单。
 */
function Methods({ data, expandPassword }: { data: SignInMethods; expandPassword: boolean }) {
  const sso = data.providers;
  if (sso.length === 0) return <PasswordForm className="mt-10" />;
  const fold = sso.length === 1 || data.password === "admins";
  return (
    <div className="mt-10">
      <div className="space-y-3">
        {sso.map((m, i) => (
          <ProviderButton key={m.id} m={m} primary={i === 0} />
        ))}
      </div>
      {fold ? (
        <Fold
          label={data.password === "admins" ? "管理员登录" : "账号密码登录"}
          open={expandPassword}
        >
          <PasswordForm />
        </Fold>
      ) : (
        <>
          <div className="my-6 flex items-center gap-3 text-xs text-faint">
            <span className="h-px flex-1 bg-line" />或<span className="h-px flex-1 bg-line" />
          </div>
          <PasswordForm />
        </>
      )}
    </div>
  );
}

function ProviderButton({ m, primary }: { m: SignInMethod; primary: boolean }) {
  const base =
    "flex h-12 w-full items-center justify-center gap-2.5 rounded-xl text-[15px] font-medium transition";
  if (m.type === "feishu") {
    return (
      <a
        href={startURL(m)}
        className={cx(
          base,
          "text-white shadow-[0_6px_20px_-8px_rgb(51_112_255/0.7)] hover:brightness-110",
        )}
        style={{ background: FEISHU_BLUE }}
      >
        <svg viewBox="0 0 48 48" className="h-[18px] w-[18px]" aria-hidden>
          <FeishuGlyph />
        </svg>
        {m.name}
      </a>
    );
  }
  return (
    <a
      href={startURL(m)}
      className={cx(
        base,
        primary ? "bg-fg text-panel hover:bg-fg/85" : "border border-line bg-panel hover:bg-sunken",
      )}
    >
      <Building className="h-[18px] w-[18px]" />
      {m.name}
    </a>
  );
}

function Fold({
  label,
  open: initial,
  children,
}: {
  label: string;
  open: boolean;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(initial);
  return (
    <div className="mt-6">
      {open ? (
        <div className="fade-up">{children}</div>
      ) : (
        <button
          type="button"
          onClick={() => setOpen(true)}
          className="mx-auto flex items-center gap-1 rounded-lg px-2 py-1 text-[13px] text-faint transition-colors outline-none hover:text-fg focus-visible:ring-4 focus-visible:ring-accent/15"
        >
          {label}
          <ChevronDown className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  );
}

function Heading({ eyebrow, title }: { eyebrow: string; title: string }) {
  return (
    <div className="text-center">
      <Logo className="mx-auto h-11 w-11" />
      <p className="mt-7 text-[13px] tracking-wide text-muted">{eyebrow}</p>
      <h1 className="mt-2 text-[28px] leading-tight font-semibold tracking-tight">{title}</h1>
    </div>
  );
}

function Shell({ wide, children }: { wide?: boolean; children: ReactNode }) {
  return (
    <div className="relative flex min-h-full flex-col items-center justify-center overflow-hidden px-5 py-16">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-x-0 -top-48 h-[520px]"
        style={{
          background: "radial-gradient(45% 55% at 50% 40%, var(--accent-soft), transparent 70%)",
        }}
      />
      <div className={cx("fade-up relative w-full", wide ? "max-w-[420px]" : "max-w-[340px]")}>
        {children}
      </div>
      <span className="absolute bottom-6 text-[12px] tracking-wide text-faint">Orvia</span>
    </div>
  );
}
