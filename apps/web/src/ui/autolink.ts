import type { gfmAutolinkLiteral } from "micromark-extension-gfm-autolink-literal";

type Constructs = NonNullable<ReturnType<typeof gfmAutolinkLiteral>["text"]>[number];
type Construct = Exclude<Constructs, unknown[] | undefined>;
type State = Exclude<ReturnType<Construct["tokenize"]>, undefined>;
type Code = Parameters<State>[0];

const codes = (chars: string) => new Set<Code>(Array.from(chars, (c) => c.charCodeAt(0)));
/** 和 @streamdown/cjk、remend 的 `cjkAutolinkBoundary` 用同一组标点，三处对网址在哪里结束的判断才一致。 */
const STOPS = codes("。．，、？！：；（）【】「」『』〈〉《》");
/** 出现在网址末尾时不算网址的一部分，和 GFM 的规则一样。 */
const TRAILING = codes("!\"'&)*,.:;?]_~");
const [OPEN, CLOSE, LESS, W, w] = Array.from("()<Ww", (c) => c.charCodeAt(0));

/** 往后看：末尾的英文标点之后就是中文标点。 */
const trail: Construct = {
  partial: true,
  tokenize(effects, ok, nok) {
    const inside: State = (code) => {
      if (!TRAILING.has(code)) return STOPS.has(code) ? ok(code) : nok(code);
      effects.consume(code);
      return inside;
    };
    return inside;
  },
};

/** 只认后面跟着中文标点的网址，其他的由 remark-gfm 处理。 */
const url: Construct = {
  name: "cjkAutolink",
  tokenize(effects, ok, nok) {
    const { previous, events } = this;
    let type: "literalAutolinkHttp" | "literalAutolinkWww";
    let seen = "";
    let depth = 0;

    const start: State = (code) => {
      if (previous !== null && /[a-z]/i.test(String.fromCharCode(previous))) return nok(code);
      type = code === W || code === w ? "literalAutolinkWww" : "literalAutolinkHttp";
      effects.enter("literalAutolink");
      effects.enter(type);
      return take(code);
    };
    const take: State = (code) => {
      seen += String.fromCharCode(code!);
      if (code === OPEN) depth++;
      if (code === CLOSE) depth--;
      effects.consume(code);
      return seen.length === 4 && !/^(http|www\.)$/i.test(seen) ? nok : inside;
    };
    const inside: State = (code) => {
      if (STOPS.has(code)) return end(code);
      // 负数是换行和制表符。
      if (code === null || code <= 32 || code === LESS || /\s/.test(String.fromCharCode(code)))
        return nok(code);
      if (TRAILING.has(code) && !(code === CLOSE && depth > 0))
        return effects.check(trail, end, take)(code);
      return take(code);
    };
    const end: State = (code) => {
      // 链接文字 `[…](…)` 里的网址不能再变成链接。
      const label = events.some(
        ([, t]) =>
          // oxlint-disable-next-line no-underscore-dangle -- micromark 用这个字段标记已经配对的方括号
          (t.type === "labelLink" || t.type === "labelImage") && !t._balanced,
      );
      if (label || !/^(https?:\/\/|www\.)[^\W_]/i.test(seen)) return nok(code);
      effects.exit(type);
      effects.exit("literalAutolink");
      return ok(code);
    };
    return start;
  },
};

const extension = { text: Object.fromEntries(Array.from("HhWw", (c) => [c.charCodeAt(0), url])) };

/**
 * 直接写在正文里的网址到中文标点为止。标准规则下要到空格才结束，`见 https://a.com，这是**重点**` 后面的文字和加粗都会算进网址。
 * @streamdown/cjk 会截短链接，但截下来的部分已经不会再解析，所以要在解析时就停下。放在 remark-gfm 之后，才会先于它的规则生效。
 */
export function remarkCjkAutolink(this: { data: () => object }) {
  // oxlint-disable-next-line oxc/no-this-in-exported-function -- unified 用 this 把处理器传给插件
  const data = this.data() as { micromarkExtensions?: unknown[] };
  (data.micromarkExtensions ??= []).push(extension);
}
