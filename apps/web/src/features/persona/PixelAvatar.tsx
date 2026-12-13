import { useMemo, useState } from "react";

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
  const fidget = animate && state === "idle" ? fidgetAt(since.at, t) : null;

  const box = look
    ? view === "full"
      ? look.character.frame.full
      : look.character.frame.avatar
    : [0, 0, 16, view === "full" ? 12 : 16];
  const height = Math.round((size * box[3]) / box[2]);
  if (!look)
    return (
      <span
        aria-hidden
        className={cx("inline-block shrink-0", className)}
        style={{ width: size, height }}
      />
    );

  const pixels = runs(
    frame(look.character, look.palette, state, t, { fidget, small: view === "avatar" }),
  );
  return (
    <svg
      aria-hidden
      viewBox={box.join(" ")}
      width={size}
      height={height}
      shapeRendering="crispEdges"
      className={cx("shrink-0", className)}
    >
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

/**
 * 待机 t 帧时正在做的小动作：第一次在 8–37 帧后，之后每次在上一次开始后 25–54 帧。
 * 用进入待机的那一帧做种子，同一段待机里的安排固定，渲染多少次结果都一样。
 */
function fidgetAt(seed: number, t: number): Fidget | null {
  const rand = mulberry32(seed);
  let at = 8 + Math.floor(rand() * 30);
  while (at <= t) {
    const [kind, length] = FIDGETS[Math.floor(rand() * FIDGETS.length)];
    if (t < at + length) return kind;
    at += 25 + Math.floor(rand() * 30);
  }
  return null;
}

function mulberry32(seed: number) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let x = Math.imul(a ^ (a >>> 15), a | 1);
    x ^= x + Math.imul(x ^ (x >>> 7), x | 61);
    return ((x ^ (x >>> 14)) >>> 0) / 4294967296;
  };
}
