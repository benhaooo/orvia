import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from "react";
import { cx } from "./cx";
import { Spinner } from "./icons";
import { Tooltip } from "./Tooltip";

type Variant = "primary" | "secondary" | "ghost" | "danger" | "destructive";
type Size = "sm" | "md";

const VARIANT: Record<Variant, string> = {
  primary: "bg-fg text-panel hover:bg-fg/85",
  secondary: "border border-line bg-panel text-fg shadow-soft hover:bg-sunken",
  ghost: "text-muted hover:bg-hover hover:text-fg",
  /** Secondary button for a risky action. */
  danger: "border border-line bg-panel text-bad hover:border-bad/40 hover:bg-bad/5",
  /** Primary button that confirms a destructive action. */
  // A deeper red in dark mode, where the theme's red is too light for white text.
  destructive: "bg-bad text-white hover:bg-bad/90 dark:bg-red-700 dark:hover:bg-red-600",
};
const SIZE: Record<Size, string> = { sm: "h-8 px-3 text-[13px] gap-1.5 rounded-lg", md: "h-9 px-3.5 text-sm gap-2 rounded-xl" };

export const Button = forwardRef<HTMLButtonElement, ButtonHTMLAttributes<HTMLButtonElement> & { variant?: Variant; size?: Size; loading?: boolean; icon?: ReactNode }>(function Button({
  variant = "secondary",
  size = "md",
  loading,
  icon,
  className,
  children,
  ...rest
}, ref) {
  return (
    <button
      ref={ref}
      {...rest}
      disabled={rest.disabled || loading}
      className={cx("inline-flex shrink-0 items-center justify-center font-medium whitespace-nowrap outline-none transition-colors focus-visible:ring-4 focus-visible:ring-accent/15 disabled:opacity-45", VARIANT[variant], SIZE[size], className)}
    >
      {loading ? <Spinner className="h-3.5 w-3.5" /> : icon}
      {children}
    </button>
  );
});

/** Square icon-only button; `label` is its tooltip and accessible name. */
export const IconButton = forwardRef<HTMLButtonElement, ButtonHTMLAttributes<HTMLButtonElement> & { label: string; active?: boolean; tooltipSide?: "top" | "right" | "bottom" | "left" }>(
  function IconButton({ label, active, tooltipSide, className, children, ...rest }, ref) {
    return (
      <Tooltip content={label} side={tooltipSide}>
        <button
          ref={ref}
          {...rest}
          aria-label={label}
          className={cx(
            "grid h-8 w-8 shrink-0 place-items-center rounded-lg outline-none transition-colors focus-visible:ring-4 focus-visible:ring-accent/15 disabled:opacity-40",
            active ? "bg-hover text-fg" : "text-muted hover:bg-hover hover:text-fg",
            className,
          )}
        >
          {children}
        </button>
      </Tooltip>
    );
  },
);
