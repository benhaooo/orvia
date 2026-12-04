import { cx } from "@/ui";
import { Calendar, Chart, Code, Doc, FilePdf, FileSheet, FileSlides, Image, Mail, Palette, Pen, Search, Sparkles, Translate } from "@/ui/icons";
import type { Skill, SkillProfile } from "../sandbox/types";

/** Skill groups on the admin page, in order. */
export const CATEGORIES: { value: string; label: string }[] = [
  { value: "docs", label: "办公文档" },
  { value: "data", label: "数据分析" },
  { value: "design", label: "设计" },
  { value: "writing", label: "写作" },
  { value: "research", label: "调研" },
  { value: "dev", label: "开发" },
  { value: "other", label: "其他" },
];

export const categoryLabel = (c: string) => CATEGORIES.find((x) => x.value === c)?.label ?? "其他";

export const ICONS: Record<string, (p: { className?: string }) => React.ReactNode> = {
  doc: Doc,
  slides: FileSlides,
  sheet: FileSheet,
  pdf: FilePdf,
  chart: Chart,
  image: Image,
  palette: Palette,
  pen: Pen,
  search: Search,
  code: Code,
  mail: Mail,
  calendar: Calendar,
  translate: Translate,
  sparkles: Sparkles,
};

// One tint per group, so the colour says what kind of skill it is.
const TINT: Record<string, string> = {
  docs: "bg-blue-500/12 text-blue-600 dark:text-blue-300",
  data: "bg-emerald-500/12 text-emerald-700 dark:text-emerald-300",
  design: "bg-violet-500/12 text-violet-600 dark:text-violet-300",
  writing: "bg-amber-500/14 text-amber-700 dark:text-amber-300",
  research: "bg-sky-500/12 text-sky-700 dark:text-sky-300",
  dev: "bg-slate-500/14 text-slate-700 dark:text-slate-300",
  other: "bg-stone-500/12 text-stone-600 dark:text-stone-300",
};

/** What a skill shows: its profile, or while that is being written, its own name and description. */
export function look(s: Pick<Skill, "name" | "description" | "profile">): SkillProfile & { pending: boolean } {
  if (s.profile) return { ...s.profile, pending: false };
  return { title: s.name, summary: s.description, details: s.description, category: "other", icon: "sparkles", examples: [], pending: true };
}

const SIZES = {
  xs: ["h-5 w-5 rounded-full", "h-3 w-3"],
  sm: ["h-7 w-7 rounded-lg", "h-3.5 w-3.5"],
  md: ["h-9 w-9 rounded-[10px]", "h-[18px] w-[18px]"],
  lg: ["h-11 w-11 rounded-xl", "h-5 w-5"],
};

export function SkillIcon({ icon, category, size = "md" }: { icon: string; category: string; size?: keyof typeof SIZES }) {
  const Icon = ICONS[icon] ?? Sparkles;
  return (
    <span className={cx("grid shrink-0 place-items-center", TINT[category] ?? TINT.other, SIZES[size][0])}>
      <Icon className={SIZES[size][1]} />
    </span>
  );
}
