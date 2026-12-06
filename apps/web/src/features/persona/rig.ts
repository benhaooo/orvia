import type { AvatarState, Character, Fidget, Sprite } from "./types";

// The rig: what each state does, for any character. A character brings its body, ears, tail and where its eyes,
// shoulders and head are (anchors); the rig puts expressions, props and effects there, frame by frame. One frame is
// a map of canvas pixels ("x,y") to colours.

/**
 * Colours of the props and effects the rig draws (paper, laptop, clock…). They are part of the pixel art, like a
 * character's palette, and read on light and dark pages alike, so they are not UI tokens.
 */
const ART = {
  white: "#FFFFFF",
  rule: "#C2B9AC",
  mark: "#FFCF3F",
  glass: "#8FD3F7",
  metal: "#9DA9BF",
  rim: "#4A3A30",
  wood: "#B8773E",
  red: "#EC5B4F",
  ask: "#7B6CF6",
  grey: "#9C9189",
  ink: "#4E6A9E",
  plane: "#D6E6F7",
  fold: "#7FA2CF",
  dark: "#2B1D14",
  shadow: "rgba(0,0,0,.13)",
};

const CLOCK = ["y...y", ".rrr.", "rwkwr", "rwkkr", "rwwwr", ".rrr."];
const CLOCK_INK: Record<string, string> = { y: ART.mark, r: ART.red, w: ART.white, k: ART.dark };
const BUBBLE = [".gggggg.", "gwwwwwwg", "gwwwwwwg", "gwwwwwwg", ".gggggg.", ".g......"];
const BUBBLE_INK: Record<string, string> = { g: ART.grey, w: ART.white };
const Z_SMALL = ["xxx", ".x.", "xxx"];
const Z_BIG = ["xxx", "..x", ".x.", "x..", "xxx"];
const QUESTION = ["xxx", "..x", ".xx", ".x.", "...", ".x."];
const PLANE: [number, number, string][] = [
  [2, 0, ART.plane],
  [3, 0, ART.plane],
  [0, 1, ART.plane],
  [1, 1, ART.plane],
  [2, 1, ART.fold],
  [1, 2, ART.fold],
];

type Eyes = "open" | "blink" | "up" | "upRight" | "down" | "left" | "right" | "closed" | "happy" | "cross" | "wide";

interface Pose {
  /** Squashed: asleep, or landing from a jump. */
  loaf: boolean;
  ears: "normal" | "perk" | "flat" | "flick";
  eyes: Eyes;
  mouth: null | "open" | "yawn";
  blush: boolean;
  tail: "a" | "b" | "up" | "down" | "wrap";
  legs: boolean;
  armL: null | "up" | "wave";
  armR: null | "up" | "throw";
}

export interface FrameOptions {
  fidget?: Fidget | null;
  /** Drawn small: leave out the effects above the head, which the avatar view cuts off. */
  small?: boolean;
  shadow?: boolean;
}

/** One frame of `state`, `t` frames after it started, as canvas pixels. */
export function frame(c: Character, palette: Record<string, string>, state: AvatarState, t: number, opts: FrameOptions = {}) {
  const { fidget = null, small = false, shadow = true } = opts;
  const px = new Map<string, string>();
  const [ox, oy] = c.frame.origin;
  const A = c.anchors;
  const ink = (role: keyof Character["roles"]) => palette[c.roles[role]];
  let dx = 0;
  let dy = 0;
  /** Moves with the character (jumps, shakes). */
  const put = (x: number, y: number, color: string) => px.set(`${ox + dx + x},${oy + dy + y}`, color);
  /** Stays where it is (the shadow, things in the air). */
  const fixed = (x: number, y: number, color: string) => px.set(`${ox + x},${oy + y}`, color);
  const sprite = (s: Sprite | undefined, shiftY = 0) =>
    s?.rows.forEach((row, j) => [...row].forEach((ch, i) => ch !== "." && palette[ch] && put(s.at[0] + i, s.at[1] + j + shiftY, palette[ch])));
  const art = (rows: string[], inks: Record<string, string>, x: number, y: number, draw = fixed) =>
    rows.forEach((row, j) => [...row].forEach((ch, i) => ch !== "." && draw(x + i, y + j, inks[ch])));
  const rect = (x0: number, y0: number, x1: number, y1: number, color: string) => {
    for (let x = x0; x <= x1; x++) for (let y = y0; y <= y1; y++) put(x, y, color);
  };

  const p: Pose = { loaf: false, ears: "normal", eyes: "open", mouth: null, blush: false, tail: every(t, 8) ? "b" : "a", legs: true, armL: null, armR: null };
  const after: (() => void)[] = [];
  const [fx, fy] = A.fx;
  const [hx, hy] = A.hold;

  switch (state) {
    case "idle":
      if (fidget === "blink") p.eyes = "blink";
      if (fidget === "left" || fidget === "right") p.eyes = fidget;
      if (fidget === "ear") p.ears = "flick";
      if (fidget === "yawn") Object.assign(p, { eyes: "closed", mouth: "yawn" });
      if (fidget === "swish") p.tail = every(t, 2) ? "b" : "up";
      break;
    case "sleep": {
      Object.assign(p, { loaf: true, eyes: "closed", legs: false, tail: "wrap" });
      const k = t % 24;
      if (!small)
        after.push(() => {
          const m = Math.floor(k / 6);
          const m2 = Math.floor(((k + 12) % 24) / 6);
          art(Z_SMALL, { x: ART.grey }, fx + m, fy - 1 - m);
          art(Z_BIG, { x: ART.grey }, fx + 1 + m2, fy - 4 - m2);
        });
      // A bubble at the nose grows, then pops.
      const b = t % 20;
      if (!A.nose) break;
      const [nx, ny] = [A.nose[0], A.nose[1] + c.loafShift];
      after.push(() => {
        if (b >= 5 && b < 9) put(nx + 1, ny + 1, ART.glass);
        else if (b >= 9 && b < 13) rect(nx + 1, ny, nx + 2, ny + 1, ART.glass);
        else if (b >= 13 && b < 18) {
          for (let x = nx + 1; x <= nx + 3; x++) for (let y = ny; y <= ny + 2; y++) if (x !== nx + 2 || y !== ny + 1) put(x, y, ART.glass);
          put(nx + 1, ny, ART.white);
        }
      });
      break;
    }
    case "think": {
      Object.assign(p, { eyes: "up", tail: every(t, 4) ? "b" : "a" });
      const k = Math.floor(t / 4) % 4;
      if (!small)
        after.push(() => {
          if (k > 0) fixed(fx, fy - 2, ART.grey);
          if (k > 1) fixed(fx + 2, fy - 3, ART.grey);
          if (k > 2) for (const [x, y] of [[4, -5], [5, -5], [4, -4], [5, -4]]) fixed(fx + x, fy + y, ART.grey);
        });
      break;
    }
    case "search": {
      // A magnifier in front of one eye, then the other; the eye behind it looks huge.
      const right = !every(t, 10);
      p.tail = "b";
      after.push(() => {
        const [ex, ey] = right ? A.eyes[1] : A.eyes[0];
        const x0 = ex - 2;
        for (let i = 0; i < 5; i++)
          for (let j = 0; j < 5; j++) {
            const edge = i === 0 || i === 4 || j === 0 || j === 4;
            const corner = (i === 0 || i === 4) && (j === 0 || j === 4);
            if (edge && !corner) put(x0 + i, ey - 1 + j, ART.rim);
            else if (!edge) put(x0 + i, ey - 1 + j, ART.glass);
          }
        const bx = right ? ex : ex - 1;
        rect(bx, ey, bx + 1, ey + 1, ink("eye"));
        put(bx + 1, ey, ART.white);
        const s = right ? 1 : -1;
        put(ex + 2 * s, ey + 3, ART.wood);
        put(ex + 3 * s, ey + 4, ART.wood);
        put(ex + 4 * s, ey + 5, ink("paw"));
      });
      break;
    }
    case "read": {
      Object.assign(p, { eyes: "down", tail: every(t, 12) ? "b" : "a" });
      const second = every(t, 6);
      after.push(() => {
        rect(hx - 3, hy, hx + 3, hy + 3, ART.white);
        for (let x = hx - 2; x <= hx + 2; x++) put(x, hy + 1, second ? ART.rule : ART.mark);
        for (let x = hx - 2; x <= hx + 1; x++) put(x, hy + 2, second ? ART.mark : ART.rule);
        put(hx - 4, hy + 1, ink("paw"));
        put(hx + 4, hy + 1, ink("paw"));
      });
      break;
    }
    case "compute": {
      Object.assign(p, { eyes: "down", tail: t % 12 < 2 ? "b" : "a" });
      const a = every(t, 2);
      after.push(() => {
        rect(hx - 4, hy, hx + 4, hy + 3, ART.metal);
        if (every(t, 5)) put(hx, hy + 2, ART.white);
        put(hx - 2, a ? hy - 1 : hy, ink("paw"));
        put(hx + 2, a ? hy : hy - 1, ink("paw"));
      });
      break;
    }
    case "send": {
      const k = t % 12;
      Object.assign(p, { eyes: "upRight", tail: "down", armR: k >= 3 && k < 5 ? "throw" : "up" });
      if (!small && k < 9)
        after.push(() => {
          const [x, y] = k < 3 ? [fx, fy] : [fx + 2 * (k - 2), fy - (k - 2)];
          for (const [i, j, color] of PLANE) fixed(x + i, y + j, color);
        });
      break;
    }
    case "sched": {
      Object.assign(p, { eyes: "upRight", ears: "perk", tail: "b" });
      const k = t % 12;
      const shake = k < 6 ? (k % 2 ? 1 : -1) : 0;
      if (!small)
        after.push(() => {
          art(CLOCK, CLOCK_INK, fx + 1 + shake, fy - 6);
          if (k < 6) for (const [x, y] of [[-1, -4], [-1, -2], [7, -4], [7, -2]]) fixed(fx + x, fy + y, ART.grey);
        });
      break;
    }
    case "write": {
      Object.assign(p, { eyes: "upRight", mouth: every(t, 2) ? "open" : null });
      const k = t % 16;
      if (!small)
        after.push(() => {
          art(BUBBLE, BUBBLE_INK, fx - 1, fy - 6);
          for (let i = 0; i < Math.min(5, k); i++) fixed(fx + i, fy - 5, ART.ink);
          for (let i = 0; i < Math.max(0, Math.min(3, k - 7)); i++) fixed(fx + i, fy - 3, ART.ink);
        });
      break;
    }
    case "ask": {
      Object.assign(p, { eyes: "wide", blush: true, ears: "perk", tail: "a", armL: every(t, 3) ? "wave" : "up" });
      const k = t % 14;
      if (k === 9) p.loaf = true;
      if (k === 10 || k === 11) dy = -1;
      const bob = every(t, 5) ? 1 : 0;
      after.push(() => art(QUESTION, { x: ART.ask }, fx, fy - 5 - bob));
      break;
    }
    case "happy": {
      Object.assign(p, { eyes: "happy", mouth: "open", blush: true, ears: "perk", tail: every(t, 2) ? "b" : "up" });
      const k = t % 10;
      dy = [0, -1, -3, -4, -4, -3, -1, 0, 0, 0][k];
      if (k === 0 || k === 7) p.loaf = true;
      if (!small) after.push(() => A.sparkles.forEach(([x, y], i) => sparkle(fixed, x, y, (t + i * 3) % 8)));
      break;
    }
    case "error": {
      Object.assign(p, { eyes: "cross", ears: "flat", tail: "down" });
      if (t < 6) dx = [-1, 1, -1, 1, -1, 0][t];
      const k = Math.floor(t / 2) % 4;
      after.push(() => {
        put(A.sweat[0], A.sweat[1] + k, ART.glass);
        put(A.sweat[0], A.sweat[1] + k + 1, ART.glass);
      });
      break;
    }
  }

  if (shadow) {
    const [x0, row, x1] = A.shadow;
    const inset = dy <= -3 ? 2 : dy < 0 ? 1 : 0;
    for (let x = x0 + inset; x <= x1 - inset; x++) fixed(x, row, ART.shadow);
  }

  // The character: tail behind, then ears, body, legs, face, arms.
  const shift = p.loaf ? c.loafShift : 0;
  sprite(c.sprites[`tail.${p.tail}`] ?? c.sprites["tail.a"]);
  sprite(c.sprites[`ears.${p.ears}`] ?? c.sprites["ears.normal"], shift);
  sprite(p.loaf ? (c.sprites.loaf ?? c.sprites.body) : c.sprites.body);
  if (p.legs) sprite(c.sprites.legs);
  drawEyes(p.eyes, A.eyes, shift, ink("eye"), put);
  const [mx, my] = [A.mouth[0], A.mouth[1] + shift];
  if (p.mouth === "open") put(mx, my, ink("mouth"));
  if (p.mouth === "yawn") {
    for (const [x, y] of [[-1, 0], [0, 0], [1, 0], [-1, 1], [1, 1]]) put(mx + x, my + y, ink("mouth"));
    put(mx, my + 1, ink("blush"));
  }
  if (p.blush) for (const [x, y] of A.blush) put(x, y + shift, ink("blush"));
  if (p.armL) {
    const [x, y] = A.armL;
    put(x, y, ink("fur"));
    put(x - 1, y - 1, ink("fur"));
    put(p.armL === "wave" ? x - 2 : x - 1, y - 2, ink("paw"));
  }
  if (p.armR) {
    const [x, y] = A.armR;
    put(x, y, ink("fur"));
    put(x + 1, y - 1, ink("fur"));
    if (p.armR === "throw") put(x + 2, y - 1, ink("paw"));
    else put(x + 1, y - 2, ink("paw"));
  }

  for (const f of after) f();
  return px;
}

/** True on every other run of `n` frames. */
const every = (t: number, n: number) => Math.floor(t / n) % 2 === 1;

function drawEyes(kind: Eyes, [[lx, ly], [rx, ry]]: Character["anchors"]["eyes"], shift: number, color: string, put: (x: number, y: number, c: string) => void) {
  const eyes: [number, number, boolean][] = [
    [lx, ly + shift, true],
    [rx, ry + shift, false],
  ];
  for (const [x, y, left] of eyes) {
    const e = (ex: number, ey: number) => put(ex, ey, color);
    switch (kind) {
      case "open":
        e(x, y);
        e(x, y + 1);
        break;
      case "blink":
        e(x, y + 1);
        break;
      case "up":
        e(x, y - 1);
        e(x, y);
        break;
      case "upRight":
        e(x + 1, y - 1);
        e(x + 1, y);
        break;
      case "down":
        e(x, y + 1);
        e(x, y + 2);
        break;
      case "left":
      case "right": {
        const s = kind === "left" ? -1 : 1;
        e(x + s, y);
        e(x + s, y + 1);
        break;
      }
      case "closed":
        e(x, y + 1);
        e(left ? x - 1 : x + 1, y + 1);
        break;
      case "happy":
        e(x - 1, y + 1);
        e(x, y);
        e(x + 1, y + 1);
        break;
      case "cross": {
        // > <
        const o = left ? -1 : 1;
        e(x + o, y - 1);
        e(x, y);
        e(x + o, y + 1);
        break;
      }
      case "wide": {
        const x0 = left ? x : x - 1;
        e(x0, y);
        e(x0 + 1, y);
        e(x0, y + 1);
        e(x0 + 1, y + 1);
        put(x0, y, ART.white);
        break;
      }
    }
  }
}

/** A twinkle: a dot, a plus, a dot, nothing. */
function sparkle(draw: (x: number, y: number, c: string) => void, x: number, y: number, phase: number) {
  if (phase >= 6) return;
  draw(x, y, ART.mark);
  if (phase === 2 || phase === 3) for (const [i, j] of [[-1, 0], [1, 0], [0, -1], [0, 1]]) draw(x + i, y + j, ART.mark);
}

/** The frame's pixels as runs of one colour per row, for drawing with few rectangles. */
export function runs(px: Map<string, string>) {
  const rows = new Map<number, [number, string][]>();
  for (const [key, color] of px) {
    const [x, y] = key.split(",").map(Number);
    let row = rows.get(y);
    if (!row) rows.set(y, (row = []));
    row.push([x, color]);
  }
  const out: { x: number; y: number; w: number; color: string }[] = [];
  for (const [y, row] of rows) {
    row.sort((a, b) => a[0] - b[0]);
    for (let i = 0; i < row.length; ) {
      let j = i;
      while (j + 1 < row.length && row[j + 1][0] === row[j][0] + 1 && row[j + 1][1] === row[i][1]) j++;
      out.push({ x: row[i][0], y, w: j - i + 1, color: row[i][1] });
      i = j + 1;
    }
  }
  return out;
}

export const SHADOW = ART.shadow;
