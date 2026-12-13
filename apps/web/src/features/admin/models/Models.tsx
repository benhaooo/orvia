import { useState } from "react";

import {
  Badge,
  Button,
  Card,
  Empty,
  Failed,
  IconButton,
  Loading,
  Menu,
  MenuItem,
  MenuSeparator,
  Switch,
  confirmDialog,
  toast,
} from "@/ui";
import { Cpu, More, Pencil, Plus, Star, Trash } from "@/ui/icons";

import { Page } from "../Page";
import { useDeleteModel, useModels, useSaveModel, useSaveService, useSetDefaultModel } from "./api";
import { modelInput, priceText, tokensText } from "./format";
import { ModelSheet } from "./ModelSheet";
import { ServiceSheet } from "./ServiceSheet";
import type { ModelCatalog, ModelEntry, ModelService } from "./types";

type Open =
  | { kind: "service"; service?: ModelService }
  | { kind: "model"; service: ModelService; model?: ModelEntry }
  | null;

export function Models() {
  const { data, error, refetch } = useModels();
  const [open, setOpen] = useState<Open>(null);
  // 每次打开抽屉递增 key 重新挂载，让表单从当前配置开始。
  const [key, setKey] = useState(0);
  const show = (o: Open) => {
    setKey((k) => k + 1);
    setOpen(o);
  };
  return (
    <Page
      title="模型"
      desc="智能体调用的模型。密钥属于模型服务，只发给该服务的地址；智能体从这里选模型，不选时用默认模型。"
      actions={
        <Button
          size="sm"
          variant="primary"
          icon={<Plus className="h-4 w-4" />}
          onClick={() => show({ kind: "service" })}
        >
          添加模型服务
        </Button>
      }
    >
      {error ? (
        <Failed error={error} onRetry={() => void refetch()} />
      ) : !data ? (
        <Loading />
      ) : (
        <List data={data} show={show} />
      )}
      {open?.kind === "service" && data && (
        <ServiceSheet
          key={key}
          service={open.service}
          presets={data.presets}
          open
          onOpenChange={(o) => !o && setOpen(null)}
        />
      )}
      {open?.kind === "model" && data && (
        <ModelSheet
          key={key}
          service={open.service}
          model={open.model}
          presets={data.presets}
          open
          onOpenChange={(o) => !o && setOpen(null)}
        />
      )}
    </Page>
  );
}

function List({ data, show }: { data: ModelCatalog; show: (o: Open) => void }) {
  if (data.services.length === 0) {
    return <Empty>还没有模型服务。添加一个后，智能体才能回复。</Empty>;
  }
  return (
    <div className="max-w-4xl space-y-5">
      {data.services.map((s) => (
        <ServiceCard
          key={s.id}
          s={s}
          presetName={data.presets.find((p) => p.provider === s.provider)?.name ?? s.provider}
          show={show}
        />
      ))}
    </div>
  );
}

function ServiceCard({
  s,
  presetName,
  show,
}: {
  s: ModelService;
  presetName: string;
  show: (o: Open) => void;
}) {
  const save = useSaveService();
  function setEnabled(enabled: boolean) {
    save.mutate(
      {
        id: s.id,
        name: s.name,
        provider: s.provider,
        api: s.api,
        baseUrl: s.baseUrl,
        apiKey: "",
        enabled,
      },
      {
        onSuccess: () => toast(enabled ? "已启用" : "已停用"),
        onError: (e) => toast(e.message, "error"),
      },
    );
  }
  return (
    <Card className="overflow-hidden">
      <div className="flex items-center gap-3 px-4 py-3.5">
        <span className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-sunken text-muted">
          <Cpu className="h-5 w-5" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2 text-[14.5px] font-medium">
            {s.name}
            {!s.enabled && <Badge>已停用</Badge>}
            {!s.hasKey && <Badge tone="warn">没有密钥</Badge>}
          </div>
          <div className="mt-0.5 truncate text-[12.5px] text-muted">
            {presetName} · <span className="font-mono text-[12px]">{s.baseUrl}</span>
          </div>
        </div>
        <Button
          size="sm"
          variant="ghost"
          icon={<Pencil className="h-3.5 w-3.5" />}
          onClick={() => show({ kind: "service", service: s })}
        >
          编辑
        </Button>
        <Button
          size="sm"
          variant="ghost"
          icon={<Plus className="h-3.5 w-3.5" />}
          onClick={() => show({ kind: "model", service: s })}
        >
          添加模型
        </Button>
        <Switch
          label={`启用「${s.name}」`}
          checked={s.enabled}
          disabled={save.isPending}
          onChange={setEnabled}
        />
      </div>
      {s.models.length > 0 ? (
        <div className="divide-y divide-line border-t border-line">
          {s.models.map((m) => (
            <ModelRow key={m.id} m={m} service={s} show={show} />
          ))}
        </div>
      ) : (
        <p className="border-t border-line px-4 py-3 text-[13px] text-faint">
          这个服务下还没有模型。
        </p>
      )}
    </Card>
  );
}

const fail = (e: Error) => toast(e.message, "error");

function ModelRow({
  m,
  service,
  show,
}: {
  m: ModelEntry;
  service: ModelService;
  show: (o: Open) => void;
}) {
  const save = useSaveModel();
  const remove = useDeleteModel();
  const setDefault = useSetDefaultModel();
  const usable = m.enabled && service.enabled;

  async function del() {
    const ok = await confirmDialog({
      title: `删除「${m.name}」？`,
      body: "删除后不能恢复。",
      confirmLabel: "删除",
      danger: true,
    });
    if (ok) remove.mutate(m.id, { onSuccess: () => toast("已删除"), onError: fail });
  }

  return (
    <div className="flex items-center gap-3 px-4 py-3">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2 text-[14px]">
          {m.name}
          {m.name !== m.model && (
            <span className="font-mono text-[12px] text-faint">{m.model}</span>
          )}
          {m.isDefault && <Badge tone="accent">默认</Badge>}
          {m.vision && <Badge>能看图</Badge>}
          {!m.enabled && <Badge>已停用</Badge>}
        </div>
        <div className="mt-0.5 text-[12.5px] text-muted">
          上下文 {tokensText(m.contextWindow, 128_000)} · 整理上限{" "}
          {tokensText(m.compactLimit, 200_000)} · {priceText(m.price)}
          {m.usedBy > 0 && ` · ${m.usedBy} 个智能体在用`}
        </div>
      </div>
      <Switch
        label={`启用「${m.name}」`}
        checked={m.enabled}
        disabled={save.isPending}
        onChange={(enabled) =>
          save.mutate(
            { ...modelInput(m), enabled, id: m.id, serviceId: service.id },
            { onError: fail },
          )
        }
      />
      <Menu
        align="end"
        trigger={
          <IconButton label="更多操作">
            <More className="h-4 w-4" />
          </IconButton>
        }
      >
        <MenuItem
          icon={<Star className="h-4 w-4" />}
          disabled={m.isDefault || !usable}
          onSelect={() =>
            setDefault.mutate(m.id, { onSuccess: () => toast("已设为默认模型"), onError: fail })
          }
        >
          设为默认模型
        </MenuItem>
        <MenuItem
          icon={<Pencil className="h-4 w-4" />}
          onSelect={() => show({ kind: "model", service, model: m })}
        >
          编辑
        </MenuItem>
        <MenuSeparator />
        <MenuItem
          icon={<Trash className="h-4 w-4" />}
          danger
          disabled={m.isDefault || m.usedBy > 0}
          onSelect={() => void del()}
        >
          删除
        </MenuItem>
      </Menu>
    </div>
  );
}
