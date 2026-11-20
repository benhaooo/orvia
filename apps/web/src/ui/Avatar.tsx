import { cx } from "./cx";

/** A person: their picture, or the last two characters of their name. */
export function Avatar({ name, src, className = "h-8 w-8 text-xs" }: { name: string; src?: string | null; className?: string }) {
  return src ? (
    <img src={src} alt="" className={cx("shrink-0 rounded-full object-cover", className)} />
  ) : (
    <span className={cx("grid shrink-0 place-items-center rounded-full bg-hover font-medium text-muted", className)}>{name.slice(-2)}</span>
  );
}

const HUES = [222, 262, 192, 152, 28, 340];

/** An agent: a soft coloured disc with the first character of its name, the hue fixed by the name. */
export function AgentAvatar({ name, className = "h-9 w-9 text-sm" }: { name: string; className?: string }) {
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  const hue = HUES[h % HUES.length];
  return (
    <span
      className={cx("grid shrink-0 place-items-center rounded-full font-semibold text-white", className)}
      style={{ background: `linear-gradient(145deg, hsl(${hue} 80% 62%), hsl(${hue + 18} 70% 46%))` }}
    >
      {name.slice(0, 1)}
    </span>
  );
}
