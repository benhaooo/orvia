import { useState } from "react";
import { navigate } from "@/app/router";
import { Button, Card, Input, Loading, Switch, cx, toast } from "@/ui";
import { Book, ChevronDown, Plus, Search } from "@/ui/icons";
import { useSkills, useToggleSkill } from "../api";
import { Page } from "../Page";
import type { Skill } from "../sandbox/types";
import { AddSkills } from "./AddSkills";
import { CATEGORIES, SkillIcon, look } from "./look";
import { SkillPage } from "./SkillPage";

/** /admin/skills: what the agents' computer knows how to do; /admin/skills/:name: one skill. */
export function Skills({ path }: { path: string }) {
  const name = path.match(/^\/admin\/skills\/([^/]+)/)?.[1];
  if (name) return <SkillPage name={decodeURIComponent(name)} />;
  return <SkillList />;
}

export const skillHref = (name: string) => `/admin/skills/${encodeURIComponent(name)}`;

function SkillList() {
  const { data: skills } = useSkills();
  const [adding, setAdding] = useState(false);
  const [q, setQ] = useState("");
  const [showOff, setShowOff] = useState(false);
  const words = q.trim().toLowerCase();
  const hit = (s: Skill) => {
    if (!words) return true;
    const l = look(s);
    return [l.title, l.summary, s.name, ...l.examples].join(" ").toLowerCase().includes(words);
  };
  const list = (skills ?? []).filter(hit);
  const on = list.filter((s) => s.enabled);
  const off = list.filter((s) => !s.enabled);

  return (
    <Page
      title="技能"
      desc="技能教智能体做一类事，比如写 Word、做 PPT、设计海报。打开了「电脑」的智能体才会用到技能。"
      actions={
        <Button variant="primary" size="sm" icon={<Plus className="h-4 w-4" />} onClick={() => setAdding(true)}>
          添加技能
        </Button>
      }
    >
      {!skills ? (
        <Loading />
      ) : skills.length === 0 ? (
        <Card className="px-6 py-12 text-center">
          <span className="mx-auto grid h-12 w-12 place-items-center rounded-2xl bg-accent-soft text-accent">
            <Book className="h-6 w-6" />
          </span>
          <div className="mt-4 text-[15px] font-medium">还没有技能</div>
          <p className="mx-auto mt-1.5 max-w-md text-[13.5px] leading-relaxed text-muted">
            先装推荐的几个：Word、PPT、Excel、PDF，智能体就能做文档交给员工。也可以从 GitHub、skills.sh 安装或上传 zip。
          </p>
          <Button variant="primary" className="mt-5" icon={<Plus className="h-4 w-4" />} onClick={() => setAdding(true)}>
            安装推荐技能
          </Button>
        </Card>
      ) : (
        <>
          <div className="relative mb-6 w-full max-w-xs">
            <Search className="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-faint" />
            <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="搜索技能" className="w-full pl-9" />
          </div>
          {list.length === 0 && <p className="py-10 text-center text-sm text-faint">没有符合条件的技能</p>}
          {CATEGORIES.map((c) => {
            const group = on.filter((s) => look(s).category === c.value);
            if (group.length === 0) return null;
            return (
              <section key={c.value} className="mb-7">
                <h2 className="mb-2.5 text-[13px] font-medium text-muted">{c.label}</h2>
                <Grid skills={group} />
              </section>
            );
          })}
          {off.length > 0 && (
            <section className="mb-7">
              <button
                type="button"
                onClick={() => setShowOff(!showOff)}
                className="mb-2.5 flex items-center gap-1 text-[13px] font-medium text-muted hover:text-fg"
              >
                <ChevronDown className={cx("h-4 w-4 transition-transform", !(showOff || words) && "-rotate-90")} />
                已停用 {off.length} 个
              </button>
              {(showOff || words) && <Grid skills={off} />}
            </section>
          )}
        </>
      )}
      <AddSkills open={adding} onClose={() => setAdding(false)} />
    </Page>
  );
}

function Grid({ skills }: { skills: Skill[] }) {
  return (
    <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
      {skills.map((s) => (
        <SkillCard key={s.id} s={s} />
      ))}
    </div>
  );
}

function SkillCard({ s }: { s: Skill }) {
  const toggle = useToggleSkill();
  const l = look(s);
  return (
    <div
      role="link"
      tabIndex={0}
      onClick={() => navigate(skillHref(s.name))}
      onKeyDown={(e) => e.key === "Enter" && navigate(skillHref(s.name))}
      className={cx(
        "group flex cursor-pointer gap-3 rounded-2xl border border-line bg-panel px-4 py-3.5 shadow-soft transition hover:border-line-strong",
        !s.enabled && "opacity-70",
      )}
    >
      <SkillIcon icon={l.icon} category={l.category} />
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className={cx("truncate text-[14px] font-medium", l.pending && "font-mono text-[13px]")}>{l.title}</span>
          {s.enabled && s.agents === 0 && (
            <span className="shrink-0 rounded-md bg-warn/10 px-1.5 py-px text-[11px] text-warn" title="还没有智能体能用这个技能">
              没有智能体在用
            </span>
          )}
        </div>
        {/* Always two lines tall, so every card in the grid is the same height. */}
        <p className="mt-0.5 line-clamp-2 h-[2lh] text-[12.5px] leading-relaxed text-muted">
          {l.pending ? "正在生成中文介绍…" : l.summary || "（没有说明）"}
        </p>
      </div>
      <span onClick={(e) => e.stopPropagation()} className="flex pt-0.5">
        <Switch checked={s.enabled} label={`启用 ${l.title}`} onChange={(v) => toggle.mutate({ skill: s, enabled: v }, { onError: (e) => toast(e.message, "error") })} />
      </span>
    </div>
  );
}
