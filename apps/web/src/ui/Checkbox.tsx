import { Checkbox as C, Switch as S } from "radix-ui";
import { cx } from "./cx";
import { Check } from "./icons";

export function Checkbox({ checked, onChange, disabled, className, id }: { checked: boolean; onChange: (v: boolean) => void; disabled?: boolean; className?: string; id?: string }) {
  return (
    <C.Root
      id={id}
      checked={checked}
      onCheckedChange={(v) => onChange(v === true)}
      disabled={disabled}
      className={cx(
        "grid h-[18px] w-[18px] shrink-0 place-items-center rounded-[5px] border border-line-strong bg-panel outline-none transition",
        "focus-visible:ring-4 focus-visible:ring-accent/15 data-[state=checked]:border-fg data-[state=checked]:bg-fg disabled:opacity-50",
        className,
      )}
    >
      <C.Indicator>
        <Check className="h-3 w-3 text-panel" />
      </C.Indicator>
    </C.Root>
  );
}

/** On / off, for settings that take effect immediately (pausing a task, enabling an entry point). */
export function Switch({ checked, onChange, disabled, label }: { checked: boolean; onChange: (v: boolean) => void; disabled?: boolean; label?: string }) {
  return (
    <S.Root
      checked={checked}
      onCheckedChange={onChange}
      disabled={disabled}
      aria-label={label}
      className="relative h-[22px] w-[38px] shrink-0 rounded-full bg-line-strong outline-none transition-colors focus-visible:ring-4 focus-visible:ring-accent/15 disabled:opacity-50 data-[state=checked]:bg-ok"
    >
      <S.Thumb className="block h-[18px] w-[18px] translate-x-[2px] rounded-full bg-white shadow-soft transition-transform data-[state=checked]:translate-x-[18px]" />
    </S.Root>
  );
}
