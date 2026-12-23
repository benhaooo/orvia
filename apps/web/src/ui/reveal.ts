import type { ExtraProps } from "react-markdown";

type Element = NonNullable<ExtraProps["node"]>;
type Node = Element["children"][number];
type Parent = { children: Node[] };

/** 淡入（0.4 秒）最多持续这么多次更新，之后就不用再单独包着了。会话里的文字最快 40 毫秒更新一次。 */
const FADING = 12;

/** 在 `cuts`（每次更新后的原文长度）处把文字切开。原文有转义或缩进时位置会有些偏差，只影响淡入的分段。 */
export function split(value: string, start: number, cuts: number[]): string[] {
  const parts: string[] = [];
  let from = 0;
  for (const cut of cuts) {
    let to = cut - start;
    // 不切开由两个编码单元组成的字符（表情、生僻字）。
    if (/[\uDC00-\uDFFF]/.test(value[to] ?? "")) to++;
    if (to <= from) continue;
    if (to >= value.length) break;
    parts.push(value.slice(from, to));
    from = to;
  }
  parts.push(value.slice(from));
  return parts;
}

/**
 * 让正在输出的 Markdown 里新到的文字淡入：每次更新带来的文字各包一层 `<span>`，新出现的那层播放动画。
 *
 * 同一个父元素里的 `<span>` 只增不减，React 才会沿用旧的、只新建最后一个，否则已经显示的字会重新淡入。
 * 所以要等整个元素都写完一阵子，才把里面的 `<span>` 一起去掉，免得长回复越积越多。
 */
export function reveal(cuts: number[]) {
  const settled = cuts.at(-FADING - 1) ?? 0;
  const visit = (parent: Parent) => {
    parent.children = parent.children.flatMap((node): Node[] => {
      if (node.type === "text") {
        if (!node.value.trim()) return [node];
        const start = node.position?.start.offset ?? 0;
        return split(node.value, start, node.position ? cuts : []).map((value) => ({
          type: "element",
          tagName: "span",
          properties: {},
          children: [{ type: "text", value }],
        }));
      }
      // 代码块自己上色，整块淡入。
      if (node.type !== "element" || node.tagName === "pre") return [node];
      const end = node.position?.end.offset;
      if (end === undefined || end > settled) visit(node);
      return [node];
    });
  };
  return (tree: Parent) => visit(tree);
}
