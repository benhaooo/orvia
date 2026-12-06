import { cx } from "./cx";

/** A person: their picture, or the last two characters of their name. */
export function Avatar({ name, src, className = "h-8 w-8 text-xs" }: { name: string; src?: string | null; className?: string }) {
  return src ? (
    <img src={src} alt="" className={cx("shrink-0 rounded-full object-cover", className)} />
  ) : (
    <span className={cx("grid shrink-0 place-items-center rounded-full bg-hover font-medium text-muted", className)}>{name.slice(-2)}</span>
  );
}
