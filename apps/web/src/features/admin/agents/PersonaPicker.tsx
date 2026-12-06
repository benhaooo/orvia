import { useState } from "react";
import { downloadPersonaPng, looks, nextLook, PixelAvatar, sameLook, usePersonaLibrary, type AvatarState, type Persona } from "@/features/persona";
import { Button, Loading, Select, cx } from "@/ui";
import { Download } from "@/ui/icons";

const PREVIEW: { value: AvatarState; label: string }[] = [
  { value: "idle", label: "空闲" },
  { value: "think", label: "思考" },
  { value: "search", label: "查找" },
  { value: "read", label: "阅读" },
  { value: "compute", label: "用电脑" },
  { value: "send", label: "发送" },
  { value: "sched", label: "定时" },
  { value: "write", label: "回复中" },
  { value: "ask", label: "等确认" },
  { value: "happy", label: "完成" },
  { value: "error", label: "出错" },
  { value: "sleep", label: "休眠" },
];

/**
 * The agent's look: every character and colourway to pick from, a big preview that acts out each state, and the PNG
 * for the Feishu bot. A new agent without a pick gets the first look no other agent wears (`taken`), as the server
 * would give it.
 */
export function PersonaPicker({ value, onChange, name, taken }: { value: Persona | null; onChange: (p: Persona) => void; name: string; taken: Persona[] }) {
  const { data: library } = usePersonaLibrary();
  const [state, setState] = useState<AvatarState>("idle");
  if (!library) return <Loading className="h-32" />;
  const shown = value ?? nextLook(library, taken);
  if (!shown) return null;

  return (
    <div className="flex flex-col gap-5 sm:flex-row">
      <div className="flex shrink-0 flex-col items-center gap-2.5 sm:w-[196px]">
        <div className="grid h-[150px] w-full place-items-center rounded-xl bg-sunken">
          <PixelAvatar persona={shown} state={state} view="full" size={168} animate />
        </div>
        <Select size="sm" value={state} options={PREVIEW} onChange={setState} aria-label="预览动作" className="w-full" />
        <Button size="sm" variant="ghost" icon={<Download className="h-4 w-4" />} onClick={() => void downloadPersonaPng(library, shown, `${name.trim() || "智能体"}.png`)}>
          下载 PNG
        </Button>
      </div>
      <div className="min-w-0 flex-1">
        <div className="grid grid-cols-[repeat(auto-fill,minmax(92px,1fr))] gap-2">
          {looks(library).map((look) => {
            const character = library.find((c) => c.id === look.character);
            const variant = character?.variants.find((v) => v.id === look.variant);
            const on = sameLook(look, shown);
            const used = taken.some((t) => sameLook(t, look));
            return (
              <button
                key={`${look.character}.${look.variant}`}
                type="button"
                aria-pressed={on}
                onClick={() => onChange(look)}
                className={cx(
                  "flex flex-col items-center gap-1 rounded-xl border px-2 pt-2.5 pb-2 transition",
                  on ? "border-accent bg-accent-soft" : "border-line hover:border-line-strong",
                )}
              >
                <PixelAvatar persona={look} size={48} />
                <span className="text-[13px]">{variant?.name ?? look.variant}</span>
                <span className="text-[11px] text-faint">{used ? "已有智能体在用" : " "}</span>
              </button>
            );
          })}
        </div>
        <p className="mt-3 text-xs leading-relaxed text-muted">
          网页里按智能体正在做的事动起来。飞书机器人的头像在飞书开放平台设置，可以下载 PNG 上传。
        </p>
      </div>
    </div>
  );
}
