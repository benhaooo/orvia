import { cx } from "./cx";

export function Segmented<T extends string | number>({
  value,
  options,
  onChange,
  className,
  disabled,
  "aria-label": ariaLabel,
}: {
  value: T;
  options: { value: T; label: string }[];
  onChange: (v: T) => void;
  className?: string;
  disabled?: boolean;
  "aria-label"?: string;
}) {
  return (
    <fieldset
      aria-label={ariaLabel}
      className={cx(
        "inline-flex max-w-full min-w-0 overflow-x-auto rounded-xl bg-sunken p-0.5 text-[13px]",
        className,
      )}
    >
      {options.map((o) => (
        <button
          key={String(o.value)}
          type="button"
          disabled={disabled}
          aria-pressed={o.value === value}
          onClick={() => onChange(o.value)}
          className={cx(
            "shrink-0 rounded-[10px] px-3 py-1 whitespace-nowrap transition-colors outline-none focus-visible:ring-2 focus-visible:ring-accent/40 disabled:cursor-not-allowed disabled:opacity-60",
            o.value === value
              ? "bg-panel font-medium text-fg shadow-soft"
              : "text-muted hover:text-fg",
          )}
        >
          {o.label}
        </button>
      ))}
    </fieldset>
  );
}
