import { useState, type ReactNode } from "react";

import { useLeaveGuard } from "@/app/leave";
import { fmtAgo, fmtNum } from "@/lib/format";
import {
  Badge,
  Button,
  Card,
  Failed,
  Input,
  Loading,
  Segmented,
  Switch,
  Table,
  Tabs,
  Td,
  Textarea,
  Th,
  Tooltip,
  Tr,
  confirmDialog,
  cx,
  toast,
} from "@/ui";

import { useDestroySandbox, useSandbox, useSaveSandbox, useTestSandbox } from "../api";
import { Page } from "../Page";
import { TabIntro } from "./parts";
import { Specs } from "./Specs";
import type {
  LiveSandbox,
  Network,
  SandboxInput,
  SandboxOverview,
  SandboxSettings,
  Spec,
} from "./types";

const KIND: Record<LiveSandbox["kind"], string> = {
  web: "网页",
  feishu_p2p: "飞书单聊",
  feishu_group: "飞书群聊",
  scheduled: "定时任务",
};
const STATE: Record<string, { label: string; tone: "ok" | "neutral" | "warn" }> = {
  running: { label: "运行中", tone: "ok" },
  paused: { label: "已暂停", tone: "neutral" },
  gone: { label: "已不存在", tone: "warn" },
  unknown: { label: "未知", tone: "neutral" },
};

type Tab = "sandboxes" | "specs" | "settings";

export function Sandbox() {
  const { data, error, refetch } = useSandbox();
  const [tab, setTab] = useState<Tab>("sandboxes");
  return (
    <Page
      title="沙箱"
      desc="沙箱是智能体的临时电脑：执行命令、读写文件，做 PPT、Word、Excel 交给员工。每个会话一台，用到才开，空闲自动暂停。在智能体的「能力」里打开「电脑」后才会用到。"
    >
      {error && !data ? (
        <Failed error={error} onRetry={() => void refetch()} />
      ) : !data ? (
        <Loading />
      ) : (
        <>
          <Status data={data} onSettings={() => setTab("settings")} />
          <Tabs
            keepMounted
            value={tab}
            onChange={setTab}
            tabs={[
              {
                value: "sandboxes",
                label: "沙箱",
                content: <Running list={data.sandboxes} specs={data.settings.specs} />,
              },
              {
                value: "specs",
                label: `规格 ${data.settings.specs.length || ""}`,
                content: <Specs settings={data.settings} />,
              },
              {
                value: "settings",
                label: "设置",
                content: <SettingsForm settings={data.settings} />,
              },
            ]}
          />
        </>
      )}
    </Page>
  );
}

function Status({ data, onSettings }: { data: SandboxOverview; onSettings: () => void }) {
  const st = data.settings;
  const running = data.sandboxes.filter((s) => s.state === "running").length;
  const paused = data.sandboxes.filter((s) => s.state === "paused").length;
  const service = !st.enabled
    ? { dot: "bg-faint", label: "未启用", sub: "在「设置」里启用" }
    : data.error
      ? { dot: "bg-bad", label: "连接异常", sub: "详情见下方" }
      : { dot: "bg-ok", label: "连接正常", sub: st.apiUrl };
  return (
    <>
      {(data.error || !st.enabled) && (
        <div
          className={cx(
            "mb-4 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl px-4 py-3 text-[13px]",
            data.error ? "bg-bad/10 text-bad" : "bg-warn/10 text-warn",
          )}
        >
          <span className="min-w-0 flex-1 break-words">
            {data.error ? `读取沙箱状态失败：${data.error}` : "沙箱还没有启用，智能体用不了电脑。"}
          </span>
          <button type="button" onClick={onSettings} className="shrink-0 font-medium underline">
            去设置
          </button>
        </div>
      )}
      <div className="mb-6 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile label="沙箱服务" sub={service.sub}>
          <span className="flex items-center gap-2 text-[16px]">
            <span className={cx("h-2 w-2 rounded-full", service.dot)} />
            {service.label}
          </span>
        </Tile>
        <Tile label="运行中" sub={`最多同时 ${st.maxRunning} 台`}>
          {running}
          <Unit>台</Unit>
        </Tile>
        <Tile label="已暂停" sub={`空闲 ${st.idleMinutes} 分钟后暂停`}>
          {paused}
          <Unit>台</Unit>
        </Tile>
        <Tile
          label="文件库"
          sub={`${(data.fileBytes / (1 << 20)).toFixed(1)} MB · 保留 ${st.fileDays} 天`}
        >
          {fmtNum(data.files)}
          <Unit>个文件</Unit>
        </Tile>
      </div>
    </>
  );
}

function Tile({ label, sub, children }: { label: string; sub: string; children: ReactNode }) {
  return (
    <Card className="min-w-0 px-4 py-3.5">
      <div className="text-xs text-muted">{label}</div>
      <div className="mt-1 text-[22px] font-semibold tracking-tight">{children}</div>
      <Tooltip content={sub}>
        <div className="mt-0.5 truncate text-xs text-faint">{sub}</div>
      </Tooltip>
    </Card>
  );
}

const Unit = ({ children }: { children: ReactNode }) => (
  <span className="ml-1 text-[13px] font-normal text-muted">{children}</span>
);

const NET: Record<string, string> = { open: "开放", closed: "关闭" };
const netLabel = (n: string) => NET[n] ?? (n.startsWith("allowlist") ? "白名单" : "—");

function Running({ list, specs }: { list: LiveSandbox[]; specs: Spec[] }) {
  const destroy = useDestroySandbox();
  const busy = destroy.isPending ? destroy.variables : null;
  return (
    <>
      <TabIntro>
        现在开着的沙箱，一个会话一台。销毁后沙箱里的草稿会删掉，已交付的文件还在。
      </TabIntro>
      <Card className="overflow-hidden p-0">
        {list.length === 0 ? (
          <p className="px-4 py-12 text-center text-sm text-faint">
            现在没有沙箱。智能体第一次用到电脑时会自动开一台。
          </p>
        ) : (
          <Table minWidth={820}>
            <thead>
              <Tr>
                <Th>会话</Th>
                <Th>使用者</Th>
                <Th>规格</Th>
                <Th>状态</Th>
                <Th>最近使用</Th>
                <Th>创建于</Th>
                <Th />
              </Tr>
            </thead>
            <tbody>
              {list.map((s) => (
                <Tr key={s.conversationId}>
                  <Td>
                    <div className="flex items-center gap-2">
                      <span className="max-w-[260px] truncate">{s.title || "未命名会话"}</span>
                      <Badge>{KIND[s.kind]}</Badge>
                      {s.deleted && <Badge tone="warn">会话已删除</Badge>}
                    </div>
                  </Td>
                  <Td className="text-muted">{s.user || "—"}</Td>
                  <Td className="text-muted">
                    {s.template ? (
                      <>
                        {specs.find((x) => x.template === s.template)?.name ?? s.template}
                        <span className="text-faint"> · 网络{netLabel(s.network)}</span>
                      </>
                    ) : (
                      "—"
                    )}
                  </Td>
                  <Td>
                    <Badge tone={(STATE[s.state] ?? STATE.unknown).tone}>
                      {(STATE[s.state] ?? STATE.unknown).label}
                    </Badge>
                  </Td>
                  <Td className="text-muted">{fmtAgo(s.lastUsedAt)}</Td>
                  <Td className="text-muted">{fmtAgo(s.createdAt)}</Td>
                  <Td className="text-right">
                    <Button
                      size="sm"
                      variant="ghost"
                      loading={busy === s.conversationId}
                      onClick={async () => {
                        const ok = await confirmDialog({
                          title: `销毁「${s.title || "未命名会话"}」的沙箱？`,
                          body: "沙箱里的草稿和脚本会被删除。已交付的文件和附件还在，下次用到时会放进新开的沙箱。",
                          confirmLabel: "销毁",
                          danger: true,
                        });
                        if (ok)
                          destroy.mutate(s.conversationId, {
                            onSuccess: () => toast("已销毁"),
                            onError: (e) => toast(e.message, "error"),
                          });
                      }}
                    >
                      销毁
                    </Button>
                  </Td>
                </Tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
    </>
  );
}

const toInput = (s: SandboxSettings): SandboxInput => {
  const { hasKey: _k, specs: _s, template: _t, ...rest } = s;
  return { ...rest, apiKey: "" };
};

type NumKey = "maxRunning" | "idleMinutes" | "keepDays" | "maxPaused" | "fileDays";
const RANGE: Record<NumKey, [number, number]> = {
  maxRunning: [1, 200],
  idleMinutes: [1, 120],
  keepDays: [1, 90],
  maxPaused: [0, 10000],
  fileDays: [1, 3650],
};
const NUMS = Object.keys(RANGE) as NumKey[];
const numsOf = (s: SandboxSettings) =>
  Object.fromEntries(NUMS.map((k) => [k, String(s[k])])) as Record<NumKey, string>;

function SettingsForm({ settings }: { settings: SandboxSettings }) {
  const [f, setF] = useState<SandboxInput>(() => toInput(settings));
  const [domains, setDomains] = useState(settings.allowDomains.join("\n"));
  // 数值输入保留原始字符串状态，允许用户清空输入框后再重新键入。
  const [nums, setNums] = useState(() => numsOf(settings));
  const [tested, setTested] = useState<{ ok: boolean; text: string } | null>(null);
  const save = useSaveSandbox();
  const test = useTestSandbox();
  const set = <K extends keyof SandboxInput>(k: K, v: SandboxInput[K]) =>
    setF((x) => ({ ...x, [k]: v }));
  const body = (): SandboxInput => ({
    ...f,
    ...(Object.fromEntries(NUMS.map((k) => [k, Number(nums[k])])) as Record<NumKey, number>),
    allowDomains: domains.split(/[\s,，]+/).filter(Boolean),
  });
  const dirty = JSON.stringify(body()) !== JSON.stringify(toInput(settings));
  const bad = NUMS.filter((k) => {
    const n = Number(nums[k]);
    return nums[k].trim() === "" || !Number.isInteger(n) || n < RANGE[k][0] || n > RANGE[k][1];
  });
  useLeaveGuard(dirty);
  const reset = () => {
    setF(toInput(settings));
    setDomains(settings.allowDomains.join("\n"));
    setNums(numsOf(settings));
  };
  // 外部配置变了（如其他管理员保存、规格页修改）时，只在没有未保存的本地修改时同步，避免覆盖正在编辑的内容。
  const [base, setBase] = useState(settings);
  if (base !== settings) {
    setBase(settings);
    if (JSON.stringify(body()) === JSON.stringify(toInput(base))) reset();
  }
  const num = (k: NumKey, label: string) => (
    <span className="mx-1.5 inline-block w-[76px] align-middle">
      <Input
        inputMode="numeric"
        aria-label={label}
        aria-invalid={bad.includes(k)}
        value={nums[k]}
        onChange={(e) => setNums({ ...nums, [k]: e.target.value.replace(/[^\d]/g, "") })}
        className={cx(
          "h-8 px-2 text-center tabular-nums",
          bad.includes(k) && "border-bad focus:border-bad",
        )}
      />
    </span>
  );

  return (
    <>
      <TabIntro>
        沙箱服务怎么连、默认能不能上网，以及开多少台、什么时候回收。改完在页面底部保存。
      </TabIntro>
      <div className="space-y-4 pb-4">
        <Group
          title="启用"
          desc="关闭后智能体看不到电脑相关的工具，已有的沙箱和文件保留。保存后生效"
        >
          <label className="flex items-center gap-3">
            <Switch checked={f.enabled} onChange={(v) => set("enabled", v)} label="启用沙箱" />
            <span className="text-[14px]">{f.enabled ? "启用" : "不启用"}</span>
          </label>
        </Group>
        <Group title="连接" desc="兼容 E2B 接口的沙箱服务，比如 CubeSandbox">
          <div className="grid gap-x-4 gap-y-3 sm:grid-cols-2">
            <Row label="服务地址" hint="控制接口">
              <Input
                value={f.apiUrl}
                onChange={(e) => set("apiUrl", e.target.value)}
                placeholder="http://127.0.0.1:3000"
              />
            </Row>
            <Row label="API Key" hint={settings.hasKey ? "已保存，留空不修改" : undefined}>
              <Input
                type="password"
                value={f.apiKey}
                onChange={(e) => set("apiKey", e.target.value)}
                placeholder={settings.hasKey ? "••••••" : ""}
              />
            </Row>
            <Row label="代理地址" hint="访问沙箱内部服务的入口">
              <Input
                value={f.proxyUrl}
                onChange={(e) => set("proxyUrl", e.target.value)}
                placeholder="http://127.0.0.1:80"
              />
            </Row>
            <Row label="路由域名">
              <Input
                value={f.domain}
                onChange={(e) => set("domain", e.target.value)}
                placeholder="cube.app"
              />
            </Row>
          </div>
          <div className="mt-4 flex flex-wrap items-center gap-3">
            <Button
              size="sm"
              loading={test.isPending}
              onClick={() =>
                test.mutate(body(), {
                  onSuccess: () => setTested({ ok: true, text: "连接正常" }),
                  onError: (e) => setTested({ ok: false, text: e.message }),
                })
              }
            >
              测试连接
            </Button>
            {tested && (
              <span
                className={cx(
                  "min-w-0 text-[13px] break-words",
                  tested.ok ? "text-ok" : "text-bad",
                )}
              >
                {tested.text}
              </span>
            )}
          </div>
        </Group>
        <Group
          title="网络"
          desc="沙箱自己访问外部的范围，智能体可以单独指定。上传、取回文件不受影响，任何模式下都访问不到内网"
        >
          <Segmented<Network>
            aria-label="默认网络"
            value={f.network}
            onChange={(v) => set("network", v)}
            options={[
              { value: "open", label: "开放" },
              { value: "allowlist", label: "白名单" },
              { value: "closed", label: "关闭" },
            ]}
          />
          {f.network === "allowlist" && (
            <Textarea
              aria-label="允许访问的域名"
              value={domains}
              onChange={(e) => setDomains(e.target.value)}
              rows={4}
              placeholder={"允许访问的域名，每行一个，比如\npypi.org\n*.example.com"}
              className="mt-3 font-mono text-[13px]"
            />
          )}
        </Group>
        <Group title="资源与回收" desc="同时开多少台，什么时候暂停和清理">
          <div className="space-y-3 text-[14px] leading-8">
            <p>
              最多同时运行{num("maxRunning", "最多同时运行台数")}台，空闲
              {num("idleMinutes", "空闲多久暂停（分钟）")}分钟后暂停
            </p>
            <p>
              暂停的最多留{num("maxPaused", "最多保留暂停的台数")}台
              <span className="text-faint">（0 表示不限）</span>，
              {num("keepDays", "多久不用销毁（天）")}
              天不用就销毁
            </p>
            <p>
              交付的文件保留{num("fileDays", "文件保留天数")}天
              <span className="text-faint">（从最后一次用到算起）</span>
            </p>
            {bad.length > 0 && (
              <p className="text-[13px] leading-normal text-bad">
                {bad
                  .map(
                    (k) =>
                      `${({ maxRunning: "同时运行", idleMinutes: "空闲暂停", keepDays: "销毁天数", maxPaused: "暂停保留", fileDays: "文件保留" } as const)[k]}要在 ${RANGE[k][0]} 到 ${RANGE[k][1]} 之间`,
                  )
                  .join("；")}
              </p>
            )}
          </div>
        </Group>
      </div>
      <div className="sticky bottom-0 -mx-1 flex items-center gap-3 border-t border-line bg-panel/95 px-1 py-3 backdrop-blur">
        <span className="flex min-w-0 flex-1 items-center gap-1.5 text-[13px] text-muted">
          {dirty && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-warn" />}
          {dirty ? "有未保存的修改" : "已保存"}
        </span>
        {dirty && (
          <Button size="sm" variant="ghost" onClick={reset}>
            放弃修改
          </Button>
        )}
        <Button
          size="sm"
          variant="primary"
          disabled={!dirty || bad.length > 0}
          loading={save.isPending}
          onClick={() =>
            save.mutate(body(), {
              onSuccess: () => toast("已保存"),
              onError: (e) => toast(e.message, "error"),
            })
          }
        >
          保存
        </Button>
      </div>
    </>
  );
}

function Group({ title, desc, children }: { title: string; desc: string; children: ReactNode }) {
  return (
    <Card className="grid gap-4 px-5 py-5 md:grid-cols-[220px_minmax(0,1fr)] md:gap-8">
      <div>
        <h3 className="text-[14px] font-medium">{title}</h3>
        <p className="mt-1 text-[12.5px] leading-relaxed text-muted">{desc}</p>
      </div>
      <div className="min-w-0">{children}</div>
    </Card>
  );
}

function Row({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1.5 flex items-baseline gap-2 text-[13px]">
        {label}
        {hint && <span className="text-xs text-faint">{hint}</span>}
      </span>
      {children}
    </label>
  );
}
