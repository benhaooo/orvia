const NAMED: Record<string, string> = {
  amp: "&",
  lt: "<",
  gt: ">",
  quot: '"',
  apos: "'",
  nbsp: "\u00a0",
  yen: "¥",
};

export const decode = (text: string) =>
  text.replace(/&(?:#(\d{1,6})|([a-z]+));/g, (all, code?: string, name?: string) =>
    code ? String.fromCodePoint(Math.min(Number(code), 0x10ffff)) : (NAMED[name ?? ""] ?? all),
  );

const CJK = /[\u3000-\u9fff\uff00-\uffef]/;

/** 标签之间的文字，空白规则和 JSX 一样：换行和缩进不算内容，同一行里的空格保留。中文折行时不补空格。 */
export function plainText(raw: string): string {
  const lines = raw.split("\n");
  const text = lines
    .map((l, i) => (i > 0 ? l.trimStart() : l))
    .map((l, i) => (i < lines.length - 1 ? l.trimEnd() : l))
    .filter(Boolean)
    .reduce((a, b) => (a && !CJK.test(a.slice(-1) + b[0]) ? `${a} ${b}` : a + b), "");
  // 模型有时在文字里写 `\n` 来换行。
  return decode(text).replaceAll("\\n", "\n");
}

/** `SegmentedControl`、`segmentedControl` 都是 `segmented-control`；`checkBox` 是 `checkbox`。 */
export const kebab = (name: string) =>
  name
    .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
    .toLowerCase()
    .replace(/^(check)-(box)$|^(text)-(area)$/, "$1$2$3$4");
