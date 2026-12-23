import { useCallback, useState } from "react";

/** 西文字符相对字号的宽度，没列出来的按 0.56 算。 */
const WIDTHS: [RegExp, number][] = [
  [/[MWmw@%]/, 0.86],
  [/[A-Z&#=+<>~]/, 0.68],
  [/[0-9]/, 0.62],
  [/[iljtfrI.,:;|/()[\]'" !-]/, 0.34],
];
const charWidth = (c: string) =>
  c.charCodeAt(0) > 0xff ? 1 : (WIDTHS.find(([chars]) => chars.test(c))?.[1] ?? 0.56);

/** 估算文字宽度。 */
export const textWidth = (s: string, size = 12) =>
  Array.from(s).reduce((w, c) => w + charWidth(c) * size, 0);

/** 估算折成几行：汉字之间都能断开，英文单词不拆，除非一个词就超过一行；标点不会排到行首。 */
export function lineCount(s: string, size: number, wrap: number): number {
  let lines = 1;
  let at = 0;
  for (const word of s.match(/(?:[\u0021-\u00ff]+|[^])[，。、；：？！）」》]*/gu) ?? []) {
    const width = textWidth(word, size);
    if (at + width > wrap && at > 0) {
      lines++;
      at = 0;
    }
    if (word === " " && at === 0) continue;
    lines += Math.max(Math.ceil(width / wrap), 1) - 1;
    at += width > wrap ? width % wrap : width;
  }
  return lines;
}

/** 元素里面能用的宽度，不含内边距；量到之前是 0。 */
export function useWidth() {
  const [width, setWidth] = useState(0);
  const ref = useCallback((el: HTMLElement | null) => {
    if (!el) return;
    // 先量一次：等观察器通知要晚一帧，那时外层已经按空的高度开始展开了。
    const style = getComputedStyle(el);
    setWidth(
      Math.floor(el.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight)),
    );
    const ro = new ResizeObserver(([e]) => setWidth(Math.floor(e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, width] as const;
}
