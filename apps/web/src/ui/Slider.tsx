import { Slider as S } from "radix-ui";

export function Slider({
  value,
  onChange,
  onCommit,
  min = 0,
  max = 100,
  step = 1,
  disabled,
  "aria-label": ariaLabel,
}: {
  value: number;
  onChange: (v: number) => void;
  /** 松开鼠标或按键时触发。 */
  onCommit?: () => void;
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  "aria-label"?: string;
}) {
  return (
    <S.Root
      value={[value]}
      onValueChange={([v]) => onChange(v)}
      onValueCommit={onCommit}
      min={min}
      max={max}
      step={step}
      disabled={disabled}
      className="relative flex h-5 w-full touch-none items-center select-none data-[disabled]:opacity-50"
    >
      <S.Track className="relative h-1.5 grow overflow-hidden rounded-full bg-hover">
        <S.Range className="absolute h-full rounded-full bg-fg" />
      </S.Track>
      <S.Thumb
        aria-label={ariaLabel}
        className="block h-[18px] w-[18px] rounded-full border border-line-strong bg-white shadow-soft transition outline-none hover:border-fg focus-visible:ring-4 focus-visible:ring-accent/15"
      />
    </S.Root>
  );
}
