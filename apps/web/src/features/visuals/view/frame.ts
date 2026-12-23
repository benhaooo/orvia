/**
 * 图的底面。单独一张图有自己的底色，和正文分开；放在带边框的一组内容或卡片里时（.framed）不再套一层。
 * --surface 是图后面的颜色，压在线条上的文字用它隔开。
 */
export const FRAME =
  "min-w-0 rounded-2xl bg-bg p-4 [--surface:var(--bg)] md:p-5 in-[.framed]:rounded-none in-[.framed]:bg-transparent in-[.framed]:p-0 in-[.framed]:[--surface:inherit] md:in-[.framed]:p-0";

/** 文字压在线条上时，用底色描边隔开。 */
export const HALO = { stroke: "var(--surface)", strokeWidth: 4, paintOrder: "stroke" } as const;
