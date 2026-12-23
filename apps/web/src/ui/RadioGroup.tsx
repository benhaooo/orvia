import { RadioGroup as R } from "radix-ui";
import type { ReactNode } from "react";

import { cx } from "./cx";

export function RadioGroup({
  value,
  onChange,
  disabled,
  className,
  children,
  "aria-label": ariaLabel,
}: {
  value: string;
  onChange: (v: string) => void;
  disabled?: boolean;
  className?: string;
  children: ReactNode;
  "aria-label"?: string;
}) {
  return (
    <R.Root
      value={value}
      onValueChange={onChange}
      disabled={disabled}
      aria-label={ariaLabel}
      className={cx("flex flex-col gap-2", className)}
    >
      {children}
    </R.Root>
  );
}

export function Radio({ value, children }: { value: string; children: ReactNode }) {
  return (
    <label className="flex items-start gap-2.5">
      <R.Item
        value={value}
        className="mt-[3px] grid h-[18px] w-[18px] shrink-0 place-items-center rounded-full border border-line-strong bg-panel transition outline-none focus-visible:ring-4 focus-visible:ring-accent/15 disabled:opacity-50 data-[state=checked]:border-fg"
      >
        <R.Indicator className="h-2.5 w-2.5 rounded-full bg-fg" />
      </R.Item>
      <span className="min-w-0">{children}</span>
    </label>
  );
}
