import type { ReactNode } from "react";
import { Tabs as T } from "radix-ui";

/** Underlined tabs: a row of labels, one panel shown. keepMounted keeps hidden panels (and what is typed in them). */
export function Tabs<V extends string>({
  value,
  onChange,
  tabs,
  keepMounted,
}: {
  value: V;
  onChange: (v: V) => void;
  tabs: { value: V; label: ReactNode; content: ReactNode }[];
  keepMounted?: boolean;
}) {
  return (
    <T.Root value={value} onValueChange={(v) => onChange(v as V)}>
      <T.List className="flex gap-1 border-b border-line">
        {tabs.map((t) => (
          <T.Trigger
            key={t.value}
            value={t.value}
            className="relative -mb-px flex items-center gap-1.5 border-b-2 border-transparent px-3 py-2.5 text-[14px] text-muted outline-none transition-colors hover:text-fg focus-visible:text-fg data-[state=active]:border-fg data-[state=active]:font-medium data-[state=active]:text-fg"
          >
            {t.label}
          </T.Trigger>
        ))}
      </T.List>
      {tabs.map((t) => (
        <T.Content key={t.value} value={t.value} forceMount={keepMounted || undefined} className="fade-up pt-6 outline-none data-[state=inactive]:hidden">
          {t.content}
        </T.Content>
      ))}
    </T.Root>
  );
}
