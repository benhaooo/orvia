import { useEffect, useRef, useState } from "react";

import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  Failed,
  Field,
  Input,
  Loading,
  Segmented,
  cx,
  toast,
} from "@/ui";
import { Upload } from "@/ui/icons";

import { useInstallSkills, usePreviewSkills, useRecommendedSkills, useUploadSkills } from "../api";
import type { FoundSkill, RecommendedSkill, Skill } from "../sandbox/types";
import { SkillIcon } from "./look";

/** 允许自由使用与分发的开源许可证白名单；不在此列的许可证会标记警告，提醒管理员自行核查。 */
export const OPEN = /^(mit|apache|bsd|isc|mpl|cc0|cc-by|unlicense)/i;

export function LicenseBadge({ license }: { license: string }) {
  if (!license) return null;
  return OPEN.test(license) ? (
    <Badge>{license}</Badge>
  ) : (
    <Badge tone="warn">许可证：{license.length > 24 ? license.slice(0, 24) + "…" : license}</Badge>
  );
}

export function sourceLink(s: Skill): string | null {
  if (s.source !== "github" || !s.sourceUrl) return null;
  if (s.sourceUrl.startsWith("https://")) return s.sourceUrl;
  const [owner, repo] = s.sourceUrl.split("/");
  return `https://github.com/${owner}/${repo}${s.path ? `/tree/${s.ref || "HEAD"}/${s.path}` : ""}`;
}

type Mode = "recommended" | "github" | "zip";

export function AddSkills({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [mode, setMode] = useState<Mode>("recommended");
  const [source, setSource] = useState("");
  const [found, setFound] = useState<FoundSkill[] | null>(null);
  const [picked, setPicked] = useState<string[]>([]);
  const preview = usePreviewSkills();
  const install = useInstallSkills();
  const upload = useUploadSkills();
  const file = useRef<HTMLInputElement>(null);
  const { data: recommended, error: recError, refetch: refetchRec } = useRecommendedSkills(open);
  const [recPicked, setRecPicked] = useState<Set<string>>(new Set());
  const [installing, setInstalling] = useState(false);
  const [dragging, setDragging] = useState(false);
  // 每次打开弹窗仅在首次加载时自动勾选尚未安装的基础推荐技能，避免部分安装后重新拉取数据时覆盖用户当前勾选状态。
  const ticked = useRef(false);
  useEffect(() => {
    if (!open) ticked.current = false;
    else if (recommended && !ticked.current) {
      ticked.current = true;
      setRecPicked(new Set(recommended.filter((r) => r.essential && !r.installed).map(key)));
    }
  }, [open, recommended]);
  const busy = installing || install.isPending || upload.isPending || preview.isPending;
  const pickZip = (f: File | undefined) => {
    if (!f) return;
    if (!f.name.toLowerCase().endsWith(".zip")) return toast("请选择 .zip 文件", "error");
    if (f.size > 100 << 20) return toast("zip 最大 100 MB", "error");
    upload.mutate(f, { onSuccess: done, onError: (err) => toast(err.message, "error") });
  };
  const chosen = (recommended ?? []).filter((r) => !r.installed && recPicked.has(key(r)));

  async function installRecommended() {
    setInstalling(true);
    const bySource = new Map<string, string[]>();
    for (const r of chosen) bySource.set(r.source, [...(bySource.get(r.source) ?? []), r.name]);
    const done: string[] = [];
    try {
      for (const [src, names] of bySource) {
        // oxlint-disable-next-line no-await-in-loop -- 逐个来源安装，失败时能说清已经装好了几个。
        const list = await install.mutateAsync({ source: src, names });
        done.push(...list.map((f) => f.name));
      }
      toast(`已安装 ${done.length} 个技能`);
      close();
    } catch (e) {
      toast((done.length ? `已安装 ${done.length} 个；` : "") + (e as Error).message, "error");
    } finally {
      setInstalling(false);
    }
  }

  const close = () => {
    setFound(null);
    setPicked([]);
    setSource("");
    setMode("recommended");
    preview.reset();
    onClose();
  };
  const done = (list: FoundSkill[]) => {
    toast(`已安装 ${list.length} 个技能，正在生成中文介绍`);
    close();
  };
  const restricted = (found ?? []).some(
    (f) => picked.includes(f.name) && f.license && !OPEN.test(f.license),
  );

  return (
    <Dialog
      open={open}
      // 安装或上传进行中禁止关闭弹窗，避免中断或丢失结果反馈。
      onOpenChange={(o) => !o && !busy && close()}
      width="w-[min(640px,calc(100vw-32px))]"
      title="添加技能"
      description="技能里的脚本只在沙箱里运行。"
      footer={
        mode === "github" && found ? (
          <>
            <Button onClick={() => setFound(null)}>返回</Button>
            <Button
              variant="primary"
              disabled={picked.length === 0}
              loading={install.isPending}
              onClick={() =>
                install.mutate(
                  { source, names: picked },
                  { onSuccess: done, onError: (e) => toast(e.message, "error") },
                )
              }
            >
              安装 {picked.length} 个
            </Button>
          </>
        ) : (
          <>
            <Button onClick={close} disabled={busy}>
              取消
            </Button>
            {mode === "recommended" ? (
              <Button
                variant="primary"
                disabled={chosen.length === 0}
                loading={installing}
                onClick={installRecommended}
              >
                安装 {chosen.length} 个
              </Button>
            ) : mode === "github" ? (
              <Button
                type="submit"
                form="skill-source"
                variant="primary"
                disabled={!source.trim()}
                loading={preview.isPending}
              >
                查找技能
              </Button>
            ) : (
              <Button
                variant="primary"
                icon={<Upload className="h-4 w-4" />}
                loading={upload.isPending}
                disabled={busy && !upload.isPending}
                onClick={() => file.current?.click()}
              >
                选择 zip 文件
              </Button>
            )}
          </>
        )
      }
    >
      {/* 固定内容区高度，避免切换标签页时弹窗高度跳动。 */}
      <div className="flex h-[min(480px,62vh)] flex-col gap-4">
        <Segmented<Mode>
          aria-label="安装方式"
          disabled={busy}
          value={mode}
          onChange={setMode}
          options={[
            { value: "recommended", label: "推荐" },
            { value: "github", label: "GitHub / skills.sh" },
            { value: "zip", label: "上传 zip" },
          ]}
        />
        <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1">
          {mode === "recommended" ? (
            recError && !recommended ? (
              <Failed error={recError} onRetry={() => void refetchRec()} />
            ) : (
              <RecommendedList data={recommended} picked={recPicked} setPicked={setRecPicked} />
            )
          ) : mode === "zip" ? (
            <button
              type="button"
              disabled={busy}
              onClick={() => file.current?.click()}
              onDragOver={(e) => {
                e.preventDefault();
                setDragging(true);
              }}
              onDragLeave={() => setDragging(false)}
              onDrop={(e) => {
                e.preventDefault();
                setDragging(false);
                pickZip(e.dataTransfer.files?.[0]);
              }}
              className={cx(
                "grid h-full w-full place-items-center rounded-xl border border-dashed px-4 text-center transition outline-none focus-visible:ring-2 focus-visible:ring-accent/40",
                dragging ? "border-accent bg-accent-soft" : "border-line hover:bg-sunken/60",
              )}
            >
              <span>
                <Upload className="mx-auto mb-3 h-6 w-6 text-faint" />
                <span className="block text-[13.5px]">
                  {upload.isPending ? "正在上传并安装…" : "把 zip 拖到这里，或点一下选择文件"}
                </span>
                <span className="mt-1 block text-[12.5px] text-muted">
                  zip 里每个带 SKILL.md 的文件夹都会装成一个技能，最大 100 MB
                </span>
              </span>
              <input
                ref={file}
                type="file"
                accept=".zip"
                hidden
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  e.target.value = "";
                  pickZip(f);
                }}
              />
            </button>
          ) : !found ? (
            <form
              id="skill-source"
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault();
                preview.mutate(source, {
                  onSuccess: (list) => {
                    setFound(list);
                    setPicked(list.length === 1 ? [list[0].name] : []);
                  },
                });
              }}
            >
              <Field
                label="来源"
                hint="例如 vercel-labs/agent-skills、https://github.com/owner/repo/tree/main/skills/xxx、https://skills.sh/owner/repo/skill"
              >
                <Input
                  value={source}
                  onChange={(e) => setSource(e.target.value)}
                  placeholder="owner/repo 或链接"
                  autoFocus
                />
              </Field>
              {preview.error && <p className="text-[13px] text-bad">{preview.error.message}</p>}
            </form>
          ) : (
            <div>
              <div className="mb-2 flex items-center text-[13px] text-muted">
                {found.length === 0 ? "这个来源里没有技能" : `找到 ${found.length} 个技能`}
                {found.length > 0 && (
                  <button
                    type="button"
                    className="ml-auto text-accent hover:underline"
                    onClick={() =>
                      setPicked(picked.length === found.length ? [] : found.map((f) => f.name))
                    }
                  >
                    {picked.length === found.length ? "全不选" : "全选"}
                  </button>
                )}
              </div>
              <div className="space-y-2">
                {found.map((f) => {
                  const on = picked.includes(f.name);
                  return (
                    <label
                      key={f.name}
                      className="flex cursor-pointer items-start gap-3 rounded-xl border border-line px-3.5 py-3 hover:bg-sunken/60"
                    >
                      <Checkbox
                        checked={on}
                        onChange={(v) =>
                          setPicked(v ? [...picked, f.name] : picked.filter((n) => n !== f.name))
                        }
                        className="mt-0.5"
                      />
                      <span className="min-w-0 flex-1">
                        <span className="flex flex-wrap items-center gap-2">
                          <span className="font-mono text-[13.5px] font-medium">{f.name}</span>
                          {f.installed && <Badge>已安装，会覆盖</Badge>}
                          <LicenseBadge license={f.license} />
                        </span>
                        <span className="mt-0.5 line-clamp-2 block text-xs leading-relaxed text-muted">
                          {f.description || "（没有说明）"}
                        </span>
                      </span>
                    </label>
                  );
                })}
              </div>
              {restricted && (
                <p className="mt-3 rounded-lg bg-warn/10 px-3 py-2 text-xs text-warn">
                  选中的技能里有非开源许可证，请先确认公司可以这样使用。
                </p>
              )}
            </div>
          )}
        </div>
      </div>
    </Dialog>
  );
}

const key = (r: RecommendedSkill) => `${r.source}#${r.name}`;

function RecommendedList({
  data,
  picked,
  setPicked,
}: {
  data?: RecommendedSkill[];
  picked: Set<string>;
  setPicked: (s: Set<string>) => void;
}) {
  if (!data) return <Loading />;
  return (
    <div className="space-y-2">
      {data.map((r) => {
        const on = picked.has(key(r));
        return (
          <label
            key={key(r)}
            className={cx(
              "flex items-start gap-3 rounded-xl border border-line px-3.5 py-3",
              r.installed ? "opacity-60" : "cursor-pointer hover:bg-sunken/60",
            )}
          >
            <Checkbox
              checked={on || r.installed}
              disabled={r.installed}
              onChange={(v) => {
                const next = new Set(picked);
                if (v) next.add(key(r));
                else next.delete(key(r));
                setPicked(next);
              }}
              className="mt-0.5"
            />
            <SkillIcon icon={r.profile.icon} category={r.profile.category} size="sm" />
            <span className="min-w-0 flex-1">
              <span className="flex flex-wrap items-center gap-2">
                <span className="text-[14px] font-medium">{r.profile.title}</span>
                {r.installed && <Badge>已安装</Badge>}
              </span>
              <span className="mt-0.5 block text-xs leading-relaxed text-muted">
                {r.profile.summary}
              </span>
              <span className="mt-0.5 block text-[11px] text-faint">
                来自 {r.source.split("/").slice(0, 2).join("/")} · {r.license}
              </span>
            </span>
          </label>
        );
      })}
    </div>
  );
}
