import { useState } from "react";
import { Badge, Checkbox, CopyButton, Field, Input, Segmented, Select, cx } from "@/ui";
import { useDepartments, useMembers } from "../api";
import { AUTH_HINT, AUTH_LABEL, type Access, type AuthMode, type Connector, type Transport } from "./types";

export function ConnectorStatus({ c }: { c: Pick<Connector, "enabled" | "status"> }) {
  if (!c.enabled) return <Badge>已停用</Badge>;
  if (c.status === "ok")
    return (
      <Badge tone="ok">
        <span className="h-1.5 w-1.5 rounded-full bg-ok" />
        运行正常
      </Badge>
    );
  if (c.status === "error")
    return (
      <Badge tone="bad">
        <span className="h-1.5 w-1.5 rounded-full bg-bad" />
        连接失败
      </Badge>
    );
  return <Badge>未测试</Badge>;
}

export const TRANSPORTS: { value: Transport; label: string; hint: string }[] = [
  { value: "auto", label: "自动检测", hint: "先试 Streamable HTTP，不行再用 SSE" },
  { value: "streamable", label: "Streamable HTTP", hint: "现在的 MCP 标准传输" },
  { value: "sse", label: "SSE（旧版）", hint: "2024 年的 HTTP+SSE 传输" },
];

/** Picks how a connector authenticates, with what each means. */
export function AuthPicker({ value, onChange }: { value: AuthMode; onChange: (v: AuthMode) => void }) {
  const modes: AuthMode[] = ["user_oauth", "identity", "shared", "none"];
  return (
    <div className="grid gap-2 sm:grid-cols-2">
      {modes.map((m) => (
        <button
          key={m}
          type="button"
          onClick={() => onChange(m)}
          className={cx(
            "rounded-xl border px-3.5 py-3 text-left transition",
            value === m ? "border-accent/60 bg-accent-soft/50 ring-4 ring-accent/10" : "border-line hover:border-line-strong hover:bg-sunken/60",
          )}
        >
          <div className="text-sm font-medium">{AUTH_LABEL[m]}</div>
          <div className="mt-0.5 text-xs leading-relaxed text-muted">{AUTH_HINT[m]}</div>
        </button>
      ))}
    </div>
  );
}

/** The fields one way of authenticating needs. Secrets show only their hint; typing replaces them. */
export function CredentialFields({
  auth,
  header,
  value,
  valueHint,
  clientId,
  clientSecret,
  hasClientSecret,
  redirectUri,
  onChange,
}: {
  auth: AuthMode;
  header: string;
  value: string;
  valueHint?: string;
  clientId: string;
  clientSecret: string;
  hasClientSecret?: boolean;
  redirectUri?: string;
  onChange: (patch: { header?: string; value?: string; clientId?: string; clientSecret?: string }) => void;
}) {
  const [manual, setManual] = useState(!!clientId);
  if (auth === "shared")
    return (
      <div className="grid gap-3 sm:grid-cols-[180px_1fr]">
        <Field label="请求头">
          <Input value={header} onChange={(e) => onChange({ header: e.target.value })} placeholder="Authorization" className="font-mono text-[13px]" />
        </Field>
        <Field label="值" hint={valueHint ? `已保存（${valueHint}），留空保持不变` : "例如 Bearer 加上令牌"}>
          <Input value={value} onChange={(e) => onChange({ value: e.target.value })} type="password" autoComplete="off" placeholder={valueHint ?? "Bearer …"} className="font-mono text-[13px]" />
        </Field>
      </div>
    );
  if (auth === "user_oauth")
    return (
      <div className="space-y-3">
        <label className="flex items-center gap-2 text-[13px] text-muted">
          <Checkbox
            checked={manual}
            onChange={(v) => {
              setManual(v);
              if (!v) onChange({ clientId: "", clientSecret: "" });
            }}
          />
          对方不支持自动注册，手动填写 Client ID
        </label>
        {manual && (
          <>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label="Client ID">
                <Input value={clientId} onChange={(e) => onChange({ clientId: e.target.value })} className="font-mono text-[13px]" />
              </Field>
              <Field label="Client Secret" hint={hasClientSecret ? "已保存，留空保持不变" : "公开客户端可以不填"}>
                <Input value={clientSecret} onChange={(e) => onChange({ clientSecret: e.target.value })} type="password" autoComplete="off" className="font-mono text-[13px]" />
              </Field>
            </div>
            {redirectUri && (
              <div>
                <div className="mb-1.5 text-[13px] font-medium">回调地址</div>
                <p className="mb-1.5 text-xs text-faint">在对方系统登记应用时填这个地址</p>
                <div className="flex items-center gap-2 rounded-xl bg-sunken py-1.5 pr-1.5 pl-3.5">
                  <span className="min-w-0 flex-1 truncate font-mono text-[12.5px]">{redirectUri}</span>
                  <CopyButton value={redirectUri} />
                </div>
              </div>
            )}
          </>
        )}
      </div>
    );
  return null;
}

/** Who may use a connector: everyone, or chosen members and departments (a department includes its sub-departments). */
export function AccessPicker({ value, onChange }: { value: Access; onChange: (v: Access) => void }) {
  const { data: members = [] } = useMembers();
  const depts = useDepartments(!value.all);
  const [q, setQ] = useState("");
  const users = new Set(value.users ?? []);
  const chosenDepts = new Map((value.departments ?? []).map((d) => [d.id, d.name]));
  const needle = q.trim();
  const shownMembers = members.filter((m) => m.status === "active" && (!needle || m.name.includes(needle)));
  const shownDepts = (depts.data ?? []).filter((d) => !needle || d.name.includes(needle));

  return (
    <div className="space-y-3">
      <Segmented
        value={value.all ? "all" : "some"}
        options={[
          { value: "all", label: "所有成员" },
          { value: "some", label: "指定成员和部门" },
        ]}
        onChange={(v) => onChange(v === "all" ? { all: true } : { all: false, users: value.users ?? [], departments: value.departments ?? [] })}
      />
      {!value.all && (
        <div className="rounded-xl border border-line">
          <div className="border-b border-line p-2">
            <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="搜索成员或部门" className="h-8 text-[13px]" />
          </div>
          {(users.size > 0 || chosenDepts.size > 0) && (
            <div className="flex flex-wrap gap-1.5 border-b border-line px-3 py-2">
              {[...chosenDepts].map(([id, name]) => (
                <Badge key={id} tone="accent">
                  部门：{name}
                </Badge>
              ))}
              {members
                .filter((m) => users.has(m.id))
                .map((m) => (
                  <Badge key={m.id} tone="accent">
                    {m.name}
                  </Badge>
                ))}
            </div>
          )}
          <div className="max-h-64 overflow-y-auto py-1">
            {depts.isError && <p className="px-3 py-2 text-xs leading-relaxed text-warn">{(depts.error as Error).message}</p>}
            {shownDepts.map((d) => (
              <label key={d.id} className="flex cursor-pointer items-center gap-2.5 px-3 py-1.5 text-[13.5px] hover:bg-sunken/60">
                <Checkbox
                  checked={chosenDepts.has(d.id)}
                  onChange={(on) => {
                    const next = new Map(chosenDepts);
                    if (on) next.set(d.id, d.name);
                    else next.delete(d.id);
                    onChange({ ...value, departments: [...next].map(([id, name]) => ({ id, name })) });
                  }}
                />
                <span className="text-faint">部门</span>
                {d.name}
              </label>
            ))}
            {shownMembers.map((m) => (
              <label key={m.id} className="flex cursor-pointer items-center gap-2.5 px-3 py-1.5 text-[13.5px] hover:bg-sunken/60">
                <Checkbox
                  checked={users.has(m.id)}
                  onChange={(on) => {
                    const next = new Set(users);
                    if (on) next.add(m.id);
                    else next.delete(m.id);
                    onChange({ ...value, users: [...next] });
                  }}
                />
                {m.name}
              </label>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

export function TransportSelect({ value, onChange }: { value: Transport; onChange: (v: Transport) => void }) {
  return <Select value={value} onChange={onChange} options={TRANSPORTS.map((t) => ({ value: t.value, label: t.label, hint: t.hint }))} className="w-full" />;
}
