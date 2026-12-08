import { useEffect, useMemo, useRef, useState } from "react";
import { cx } from "@/ui";
import { resolve, usePersonaLibrary } from "./api";
import { useTick } from "./clock";
import { frame, runs } from "./rig";
import type { AvatarState, Fidget, Persona } from "./types";

/**
 * 按指定 `state` 绘制智能体的像素角色，无外框，角色本身即头像。
 *
 * `view="avatar"` 为贴合角色的正方形视图（用于列表行与侧边栏）；`view="full"` 在上方与四周预留空间以容纳气泡和特效。
 * 像素画需按网格整数倍缩放才能保持边缘锐利：avatar 视图宽 16px，建议尺寸 32 或 48；full 视图宽 24px，建议尺寸 96、120、168。
 * 仅当 `animate` 为 true 时播放动画，其余情况固定显示该状态的首帧。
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
