import remend from "remend";

const MASK = "〓";
const CJK = /[〓\p{sc=Han}\p{sc=Hiragana}\p{sc=Katakana}\p{sc=Hangul}]/gu;

const OPTIONS = {
  // 这几项会改写已经写完的内容，输出中和写完后的显示会不一样。
  singleTilde: false,
  comparisonOperators: false,
  htmlTags: false,
  // 和 @streamdown/cjk 搭配时要打开：两边都认为网址到中文标点为止。
  cjkAutolinkBoundary: true,
};

/**
 * 补全还在输出的 Markdown 末尾没写完的加粗、行内代码、链接等，免得先露出 `**` 再变成加粗。
 *
 * remend 按英文规则判断 `**` 能不能开头或结尾，`这是**“重点”**内容` 会被它多补一个 `**`；
 * 解析器用的 @streamdown/cjk 放宽了中文的规则。先把汉字都换成标点再补全，两边的判断才一致，补完按顺序换回来。
 */
export function closeUnfinished(text: string): string {
  // 末尾的标记后面还没有字，分不清是开头还是结尾，先去掉：是结尾的话会被补回来。
  const settled = text.replace(/\\?[*_~`[]+$/, "");
  const chars = settled.match(CJK) ?? [];
  let i = 0;
  return remend(settled.replace(CJK, MASK), OPTIONS).replaceAll(MASK, () => chars[i++] ?? "");
}
