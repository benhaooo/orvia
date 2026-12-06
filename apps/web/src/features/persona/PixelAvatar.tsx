import { useEffect, useMemo, useRef, useState } from "react";
import { cx } from "@/ui";
import { resolve, usePersonaLibrary } from "./api";
import { useTick } from "./clock";
import { frame, runs } from "./rig";
import type { AvatarState, Fidget, Persona } from "./types";

/**
 * An agent drawn as its pixel character, doing `state`. No frame around it: the character is the avatar.
 *
 * `view="avatar"` is a square around the character, for rows and the rail; `view="full"` adds room above and around
 * it for bubbles and effects. Pixel art stays crisp at whole multiples of the grid: the avatar view is 16 pixels, so
 * 32 or 48; the full view is 24 wide, so 96, 120, 168. Only `animate` avatars move; the rest show the state's first
 * frame.
 */
export function PixelAvatar({
  persona,
  state = "idle",
  size,
  view = "avatar",
  animate = false,
  className,
}: {
  persona: Persona | undefined;
  state?: AvatarState;
  size: number;
  view?: "avatar" | "full";
  animate?: boolean;
  className?: string;
}) {
  const { data: library } = usePersonaLibrary();
  const look = useMemo(() => resolve(library, persona), [library, persona]);
  const tick = useTick(animate);
  // Each state plays from its first frame.
  const [since, setSince] = useState({ state, at: tick });
  if (since.state !== state) setSince({ state, at: tick });
  const t = animate ? Math.max(0, tick - since.at) : 0;
  const fidget = useFidget(animate && state === "idle", tick);

  const box = look ? (view === "full" ? look.character.frame.full : look.character.frame.avatar) : [0, 0, 16, view === "full" ? 12 : 16];
  const height = Math.round((size * box[3]) / box[2]);
  if (!look) return <span aria-hidden className={cx("inline-block shrink-0", className)} style={{ width: size, height }} />;

  const pixels = runs(frame(look.character, look.palette, state, t, { fidget, small: view === "avatar" }));
  return (
    <svg aria-hidden viewBox={box.join(" ")} width={size} height={height} shapeRendering="crispEdges" className={cx("shrink-0", className)}>
      {pixels.map((r) => (
        <rect key={`${r.x},${r.y}`} x={r.x} y={r.y} width={r.w} height={1} fill={r.color} />
      ))}
    </svg>
  );
}

const FIDGETS: [Fidget, number][] = [
  ["blink", 2],
  ["blink", 2],
  ["left", 12],
  ["right", 12],
  ["ear", 4],
  ["swish", 8],
  ["yawn", 14],
];

/** Now and then, while idle: blink, look aside, twitch an ear, swish the tail, yawn. */
function useFidget(on: boolean, tick: number): Fidget | null {
  const [current, setCurrent] = useState<{ kind: Fidget; until: number } | null>(null);
  const next = useRef(0);
  useEffect(() => {
    if (!on) {
      next.current = 0;
      setCurrent(null);
      return;
    }
    if (!next.current) next.current = tick + 8 + Math.floor(Math.random() * 30);
    if (current && tick >= current.until) setCurrent(null);
    else if (!current && tick >= next.current) {
      const [kind, length] = FIDGETS[Math.floor(Math.random() * FIDGETS.length)];
      setCurrent({ kind, until: tick + length });
      next.current = tick + 25 + Math.floor(Math.random() * 30);
    }
  }, [on, tick, current]);
  return on ? (current?.kind ?? null) : null;
}
