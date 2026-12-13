import { useState } from "react";

import { navigate } from "@/app/router";
import { Button, Field, Input, Sheet, cx, toast } from "@/ui";
import { ArrowLeft } from "@/ui/icons";

import { useCreateConnector, useTemplates } from "../api";
import { ConnectorMark } from "./marks";
import { AuthPicker, CredentialFields, TransportSelect } from "./parts";
import type { AuthMode, Template, Transport } from "./types";

interface Form {
  template: string;
  name: string;
  slug: string;
  url: string;
  description: string;
  transport: Transport;
  auth: AuthMode;
  header: string;
  value: string;
  clientId: string;
  clientSecret: string;
}

const fromTemplate = (t: Template): Form => ({
  template: t.id,
  name: t.id === "custom" ? "" : t.name,
  slug: t.slug,
  url: t.url,
  description: t.id === "custom" ? "" : t.description,
  transport: t.transport,
  auth: t.auth,
  header: "Authorization",
  value: "",
  clientId: "",
  clientSecret: "",
});

/** 每次打开都应是一个新表单：调用方在打开时换一个 key。 */
export function AddSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { data: templates = [] } = useTemplates();
  const create = useCreateConnector();
  const [form, setForm] = useState<Form | null>(null);
  const template = templates.find((t) => t.id === form?.template);

  const set = (patch: Partial<Form>) => setForm((f) => f && { ...f, ...patch });

  function submit() {
    if (!form) return;
    create.mutate(
      {
        template: form.template,
        name: form.name,
        slug: form.slug,
        url: form.url,
        description: form.description,
        transport: form.transport,
        auth: form.auth,
        ...(form.auth === "shared" ? { header: form.header, value: form.value } : {}),
        ...(form.auth === "user_oauth" && form.clientId
          ? { clientId: form.clientId, clientSecret: form.clientSecret }
          : {}),
      },
      {
        onSuccess: (c) => {
          onClose();
          toast("已添加，正在连接");
          navigate(`/admin/connectors/${c.id}`);
        },
      },
    );
  }

  return (
    <Sheet
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={
        form
          ? template?.id === "custom"
            ? "添加自建服务"
            : `添加 ${template?.name ?? ""}`
          : "添加连接器"
      }
      description={form ? template?.hint : "从常用服务开始，或接入公司自己的系统"}
      footer={
        form && (
          <>
            {create.error && (
              <span className="mr-auto self-center text-sm text-bad">{create.error.message}</span>
            )}
            <Button onClick={() => setForm(null)} icon={<ArrowLeft className="h-4 w-4" />}>
              换一个
            </Button>
            <Button variant="primary" loading={create.isPending} onClick={submit}>
              添加并测试连接
            </Button>
          </>
        )
      }
    >
      {!form ? (
        <div className="grid gap-2.5 sm:grid-cols-2">
          {templates.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setForm(fromTemplate(t))}
              className={cx(
                "flex items-start gap-3 rounded-xl border border-line px-3.5 py-3 text-left transition hover:border-line-strong hover:bg-sunken/60",
                t.id === "custom" && "sm:col-span-2",
              )}
            >
              <ConnectorMark template={t.id} size="h-9 w-9 rounded-[11px]" />
              <span className="min-w-0">
                <span className="block text-sm font-medium">{t.name}</span>
                <span className="mt-0.5 block text-xs leading-relaxed text-muted">
                  {t.description}
                </span>
              </span>
            </button>
          ))}
        </div>
      ) : (
        <div className="space-y-5">
          <div className="grid gap-4 sm:grid-cols-[1fr_180px]">
            <Field label="名称">
              <Input
                value={form.name}
                onChange={(e) => set({ name: e.target.value })}
                maxLength={40}
                placeholder="比如：客户管理系统"
                autoFocus
              />
            </Field>
            <Field label="标识" hint="英文小写，保存后不能改">
              <Input
                value={form.slug}
                onChange={(e) =>
                  set({ slug: e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, "") })
                }
                maxLength={24}
                placeholder="crm"
                className="font-mono text-[13px]"
              />
            </Field>
          </div>
          <Field label="服务地址" hint="MCP 服务的 URL。内网地址可以用 http，公网地址必须用 https">
            <Input
              value={form.url}
              onChange={(e) => set({ url: e.target.value })}
              placeholder="https://mcp.example.com/mcp"
              className="font-mono text-[13px]"
            />
          </Field>
          <Field label="协议">
            <TransportSelect value={form.transport} onChange={(transport) => set({ transport })} />
          </Field>
          <div>
            <div className="mb-1.5 text-[13px] font-medium">身份方式</div>
            <p className="mb-2.5 text-xs text-faint">智能体以谁的身份访问这个系统</p>
            <AuthPicker value={form.auth} onChange={(auth) => set({ auth })} />
          </div>
          <CredentialFields
            auth={form.auth}
            header={form.header}
            value={form.value}
            clientId={form.clientId}
            clientSecret={form.clientSecret}
            onChange={(p) => set(p)}
          />
          {form.auth === "identity" && (
            <p className="rounded-xl bg-sunken px-3.5 py-3 text-xs leading-relaxed text-muted">
              添加后会生成一把签名密钥，在连接器的「设置」里查看，配到你们的 MCP
              服务上用来校验员工身份。
            </p>
          )}
          <Field label="备注" hint="给管理员看，可以不填">
            <Input
              value={form.description}
              onChange={(e) => set({ description: e.target.value })}
              maxLength={200}
            />
          </Field>
        </div>
      )}
    </Sheet>
  );
}
