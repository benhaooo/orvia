import { Select as S } from "radix-ui";
import { cx } from "./cx";
import { Check, ChevronDown } from "./icons";

export interface SelectOption<T extends string> {
  value: T;
  label: string;
  /** Second line in the list, e.g. what a role may do. */
  hint?: string;
}

/** A dropdown in our style (the list is ours, not the browser's). Option values must be non-empty strings. */
export function Select<T extends string>({
  value,
  options,
  onChange,
  placeholder,
  size = "md",
  disabled,
  className,
  "aria-label": ariaLabel,
}: {
  value: T | undefined;
  options: SelectOption<T>[];
  onChange: (v: T) => void;
  placeholder?: string;
  size?: "sm" | "md";
  disabled?: boolean;
  className?: string;
  "aria-label"?: string;
}) {
  return (
    <S.Root value={value} onValueChange={(v) => onChange(v as T)} disabled={disabled}>
      <S.Trigger
        aria-label={ariaLabel}
        className={cx(
          "inline-flex items-center justify-between gap-2 rounded-xl border border-line bg-panel text-left whitespace-nowrap shadow-soft outline-none transition",
          "hover:border-line-strong focus-visible:border-accent/60 focus-visible:ring-4 focus-visible:ring-accent/10 disabled:opacity-50 data-[placeholder]:text-faint",
          size === "sm" ? "h-8 px-2.5 text-[13px]" : "h-9 px-3 text-sm",
          className,
        )}
      >
        <S.Value placeholder={placeholder} />
        <S.Icon>
          <ChevronDown className="h-3.5 w-3.5 text-faint" />
        </S.Icon>
      </S.Trigger>
      <S.Portal>
        <S.Content
          position="popper"
          sideOffset={6}
          collisionPadding={8}
          className="pop z-50 max-h-[var(--radix-select-content-available-height)] min-w-[var(--radix-select-trigger-width)] overflow-hidden rounded-xl border border-line bg-panel p-1 shadow-float"
        >
          <S.Viewport>
            {options.map((o) => (
              <S.Item
                key={o.value}
                value={o.value}
                className="relative flex cursor-default flex-col rounded-lg py-1.5 pr-3 pl-8 text-[13.5px] outline-none select-none data-[disabled]:opacity-40 data-[highlighted]:bg-hover"
              >
                <S.ItemIndicator className="absolute top-2 left-2.5">
                  <Check className="h-3.5 w-3.5 text-accent" />
                </S.ItemIndicator>
                <S.ItemText>{o.label}</S.ItemText>
                {o.hint && <span className="text-[12px] text-faint">{o.hint}</span>}
              </S.Item>
            ))}
          </S.Viewport>
        </S.Content>
      </S.Portal>
    </S.Root>
  );
}
