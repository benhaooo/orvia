import { useEffect, useState, type ReactNode } from "react";

import { navigate } from "@/app/router";
import { ChangePasswordDialog, FEISHU_BLUE, FeishuGlyph, type Me } from "@/features/auth";
import { GrantsList } from "@/features/grants";
import { PaneHeader } from "@/layout/PaneHeader";
import { Avatar, Button, Card, Loading, confirmDialog, cx, toast } from "@/ui";
import { Building, Lock } from "@/ui/icons";

import { linkFeishu, useProfile, useUnlinkFeishu } from "./api";
import { linkLater, skippedLink } from "./onboarding";

/** 当前用户的个人页面：展示身份信息、登录方式、已关联平台及授权列表。 */
export function AccountPage({ me }: { me: Me }) {
  const { data } = useProfile();
  const unlink = useUnlinkFeishu();
  const [password, setPassword] = useState(false);
  const params = new URLSearchParams(location.search);
  const failure = params.get("error");

  const justLinked = params.get("linked") === "feishu";
  useEffect(() => {
    if (!justLinked) return;
    toast("已关联飞书");
    navigate("/me", { replace: true });
  }, [justLinked]);

  async function unlinkFeishu() {
    const ok = await confirmDialog({
      title: "解除飞书关联？",
      body: "解除后不能再用飞书技能（查飞书文档、读群聊、发消息）。之后在飞书里找机器人，会被当成另一个新成员，需要再到这里关联回来。",
      confirmLabel: "解除关联",
      danger: true,
    });
    if (ok)
      unlink.mutate(undefined, {
        onSuccess: () => toast("已解除关联"),
        onError: (e) => toast(e.message, "error"),
      });
  }

  return (
    <>
      <PaneHeader title="个人设置" />
      <div className="page-scroll min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[680px] space-y-6 px-5 py-8 md:px-8">
          <div className="flex items-center gap-4">
            <Avatar name={me.name} src={me.avatarUrl} className="h-14 w-14 text-base" />
            <div className="min-w-0">
              <div className="truncate text-[20px] font-semibold tracking-tight">{me.name}</div>
              <div className="mt-0.5 truncate text-[13.5px] text-muted">
                {me.role === "admin" ? "管理员" : "成员"}
                {data?.email && ` · ${data.email}`}
              </div>
            </div>
          </div>

          {failure && (
            <p className="rounded-xl bg-bad/8 px-4 py-3 text-[13.5px] leading-relaxed text-bad">
              {failure}
            </p>
          )}

          {!data ? (
            <Loading />
          ) : (
            <>
              {data.feishu.available && !data.feishu.linked && (
                <div className="rounded-2xl border border-accent/30 bg-accent-soft px-5 py-4">
                  <div className="text-[15px] font-semibold">先关联你的飞书账号</div>
                  <p className="mt-1 text-[13.5px] leading-relaxed text-muted">
                    关联后，在飞书里找机器人和在网页上是同一个你：对话、授权、定时任务都在一起，也能用查飞书文档、读群聊这些技能。
                  </p>
                  <div className="mt-3.5 flex items-center gap-2">
                    <Button variant="primary" size="sm" onClick={linkFeishu}>
                      关联飞书
                    </Button>
                    {!skippedLink(me.id) && (
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => {
                          linkLater(me.id);
                          navigate("/");
                        }}
                      >
                        以后再说
                      </Button>
                    )}
                  </div>
                </div>
              )}

              {data.feishu.available && (
                <Section
                  title="关联的平台"
                  desc="关联后，在这些平台里找机器人也是你自己，能用它们的技能。"
                >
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
                    status={data.feishu.linked ? "已关联 · 也可以用飞书登录网页" : "未关联"}
                  >
                    {data.feishu.linked ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        loading={unlink.isPending}
                        onClick={() => void unlinkFeishu()}
                      >
                        解除关联
                      </Button>
                    ) : (
                      <Button size="sm" onClick={linkFeishu}>
                        关联
                      </Button>
                    )}
                  </Row>
                </Section>
              )}

              <Section title="登录方式">
                <Row
                  mark={
                    <Mark className="bg-sunken text-muted">
                      <Lock className="h-5 w-5" />
                    </Mark>
                  }
                  title="账号密码"
                  status={
                    data.hasPassword
                      ? `已设置 · ${data.email}`
                      : "未设置 · 需要时请管理员在「成员」里给你设置"
                  }
                >
                  {data.hasPassword && (
                    <Button size="sm" variant="ghost" onClick={() => setPassword(true)}>
                      修改密码
                    </Button>
                  )}
                </Row>
                {data.sso.map((name) => (
                  <Row
                    key={name}
                    mark={
                      <Mark className="bg-sunken text-muted">
                        <Building className="h-5 w-5" />
                      </Mark>
                    }
                    title="单点登录"
                    status={`已关联 · 登录页上的「${name}」`}
                  />
                ))}
              </Section>
            </>
          )}

          <Section
            title="我的授权"
            desc="智能体可以用你自己的账号访问这些系统，只能看到你本来就有权限的内容。"
          >
            <GrantsList />
          </Section>
        </div>
      </div>
      <ChangePasswordDialog open={password} onOpenChange={setPassword} />
    </>
  );
}

function Section({ title, desc, children }: { title: string; desc?: string; children: ReactNode }) {
  return (
    <section>
      <h2 className="text-[15px] font-semibold">{title}</h2>
      {desc && <p className="mt-1 text-[13px] text-muted">{desc}</p>}
      <Card className="mt-3 divide-y divide-line">{children}</Card>
    </section>
  );
}

function Row({
  mark,
  title,
  status,
  children,
}: {
  mark: ReactNode;
  title: string;
  status: string;
  children?: ReactNode;
}) {
  return (
    <div className="flex items-center gap-4 px-5 py-4">
      {mark}
      <div className="min-w-0 flex-1">
        <div className="text-[14.5px] font-medium">{title}</div>
        <div className="mt-0.5 truncate text-[13px] text-muted">{status}</div>
      </div>
      {children}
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
