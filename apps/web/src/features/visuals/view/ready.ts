// 正在输出时，哪些内容可以先显示。

import { LAYOUT } from "../compiler/tags";
import type { UiNode } from "../types";
import { rowsOf, spanOf, tracks } from "./grid";
import { text, type ElementNode, type Props } from "./props";

/** 居中的文字每多一个字都会左右移动。 */
const centered = (n: ElementNode) => n.props.align === "center";
/** 上下居中时，每多一行都会整体上移。 */
const middle = ({ justify, align, height }: Props) =>
  /^(?:center|end)$/.test(text(justify) ?? (height ? text(align) : "") ?? "");
const TEXT = new Set(["text", "title", "caption", "label"]);

/**
 * 正在输出时可以先显示的子节点，保证已经显示的不会移位：居中的内容写完一项显示一项，上下居中的要全部写完；
 * 行列对齐的网格写完一行显示一行，因为同一行的格子一样高，后面的会把前面的撑高。
 */
export function ready(parent: ElementNode): UiNode[] {
  const { children } = parent;
  const last = children.at(-1);
  if (!parent.props.unfinished || !last) return children;
  const open = "text" in last || !!last.props.unfinished;
  if (parent.tag === "grid" && !rowsOf(parent)) {
    const { shares, fixed } = tracks(parent);
    if (!fixed) return children;
    let at = 0;
    let whole = 0;
    for (const [i, n] of (open ? children.slice(0, -1) : children).entries()) {
      at += "tag" in n ? spanOf(n.props) : 1;
      if (at % shares.length === 0) whole = i + 1;
    }
    return children.slice(0, whole);
  }
  if (parent.tag === "box" && middle(parent.props)) return [];
  const moves = centered(parent) || ("tag" in last && TEXT.has(last.tag) && centered(last));
  return open && moves ? children.slice(0, -1) : children;
}

/** 只有布局标签，还没有能看见的内容。正在输出时继续显示光标，写完了仍是这样就是没画出来。 */
export const isBlank = (n: UiNode): boolean =>
  "tag" in n &&
  LAYOUT.has(n.tag) &&
  !n.props.background &&
  !n.props.title &&
  ready(n).every(isBlank);
