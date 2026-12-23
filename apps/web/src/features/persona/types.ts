/** 角色像素网格上的坐标点：[列, 行]。 */
export type Pt = [number, number];

/** 由调色板 key 组成的像素行数组（'.' 表示透明），左上角锚定在 `at` 坐标。 */
export interface Sprite {
  at: Pt;
  rows: string[];
}

export interface Character {
  id: string;
  name: string;
  order: number;
  palette: Record<string, string>;
  variants: { id: string; name: string; palette: Record<string, string> }[];
  roles: { fur: string; eye: string; mouth: string; paw: string; blush: string };
  /** 包含 body、loaf（趴扁/团起形态，用于睡觉或落地）、legs、ears.normal|perk|flat|flick、tail.a|b|up|down|wrap。 */
  sprites: Record<string, Sprite>;
  anchors: {
    eyes: [Pt, Pt];
    /** 入睡状态下吹鼻涕泡的起点；省略时表示不绘制气泡。 */
    nose?: Pt;
    mouth: Pt;
    blush: [Pt, Pt];
    armL: Pt;
    armR: Pt;
    hold: Pt;
    fx: Pt;
    sweat: Pt;
    /** 脚底阴影的 [起始列, 所在行, 结束列]。 */
    shadow: [number, number, number];
    sparkles: Pt[];
  };
  loafShift: number;
  /** 网格原点在画布上的位置，以及两种裁剪视图：full（包含道具与特效的完整范围）和 avatar（贴合角色的正方形区域）。 */
  frame: {
    origin: Pt;
    full: [number, number, number, number];
    avatar: [number, number, number, number];
  };
}

export interface Persona {
  character: string;
  variant: string;
}

export type AvatarState =
  | "idle"
  | "sleep"
  | "think"
  | "search"
  | "read"
  | "compute"
  | "send"
  | "sched"
  | "write"
  | "ask"
  | "happy"
  | "held"
  | "error";

export type Fidget = "blink" | "left" | "right" | "ear" | "swish" | "yawn";
