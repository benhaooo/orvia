import { cx } from "./cx";

/** A small group of mutually exclusive options. */
export function Segmented<T extends string | number>({ value, options, onChange, className }: { value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; className?: string }) {
  return (
    <div className={cx("inline-flex rounded-xl bg-sunken p-0.5 text-[13px]", className)}>
      {options.map((o) => (
        <button
          key={String(o.value)}
          onClick={() => onChange(o.value)}
          className={cx("rounded-[10px] px-3 py-1 transition-colors", o.value === value ? "bg-panel font-medium text-fg shadow-soft" : "text-muted hover:text-fg")}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}
