// 解析标签、`{#if}`、`{#each}` 和文字。遇到 JavaScript 交给 script.ts，那边遇到标签再交回来。

import {
  boundNames,
  declarations,
  readExpression,
  readItem,
  readPattern,
  readStatement,
  type TagReader,
} from "./script";
import { EMPTY, LAYOUT, PROGRESSIVE, VERBATIM, WHOLE } from "./tags";
import { decode, kebab, plainText } from "./text";
import type { Code, ElementNode, Node, Prop, Report } from "./tree";

const SPACE = /(?:\s|\/\*[^]*?\*\/)*/y;
const NAME = /[A-Za-z_][\w:.-]*/y;
const COMMENT = /<!--[^]*?(?:-->|$)|\{\s*\/\*[^]*?(?:\*\/\s*\}|$)/y;
const TEXT = /(?:[^<{]|<(?![A-Za-z/!>]|$))+/y;
/** 一条语句的开头。末尾只有英文和符号的半行，可能是语句刚开始写，先不显示。 */
const STATEMENT = String.raw`(?:const|let|var|function)\s|(?:for|if|while)\s*\(|[\w$]+(?:\.[\w$]+|\[[^\]\n]*\])*\s*(?:\(|[-+*/]?=[^=]|\+\+)|[\w$][^\n<{\u0080-\uffff]*$`;
const NEXT_STATEMENT = new RegExp(
  String.raw`\s*(?:\n\s*(?=${STATEMENT})|\{\s*@?(?=(?:const|let|var|function)\s))`,
  "y",
);
const MIXED_TEXT = new RegExp(
  String.raw`(?:(?!\s*\n\s*(?:\/\/|${STATEMENT}))(?:[^<{]|<(?![A-Za-z/!>]|$)))+`,
  "y",
);
const CLOSE_TAG = /<\/\s*([A-Za-z][\w.-]*)?\s*>/y;
/** 块的后续部分：`{:else if`、`{:else}`、`{/if}`。 */
const BLOCK_PART = /\{\s*(?:(:else\s*if)\b|(:else)\s*\}|\/(\w+)\s*\})/y;
const HALF_CLOSE = /(?:<\/[^>]*|\{\s*[:/][^}]*)$/y;
/** 属性写完之后可能出现的内容，用来判断是不是只漏了一个 `}`。 */
const NEXT_IN_TAG = /\s*(?:\/?>|\{\.\.\.|[A-Za-z_][\w:-]*\s*(?:=|\/?>|\s[A-Za-z_]))/y;

const UNFINISHED = Symbol("unfinished");
/** 写错了。已经记录，并跳到能继续读的地方。 */
const WRONG = Symbol("wrong");

export class Markup {
  constructor(
    private source: string,
    private pos: number,
    private readonly report: Report,
    /** 源码还在输出：没写完的标签会带上 `unfinished`，由组件决定先显示什么。 */
    private readonly writing: boolean,
    /** 读一条夹在标签之间的语句，返回接着读的位置；源码可能被修正过，但只会改这条语句里的内容。 */
    private readonly execute: (at: number) => { source: string; end: number },
  ) {}

  readonly readTag: TagReader = (at) => {
    const inner = new Markup(this.source, at, this.report, this.writing, this.execute);
    return { node: inner.element([]), end: inner.pos };
  };

  /**
   * 读子节点，停在源码末尾，或者能结束某一层的地方（不读掉它，由那一层自己处理）。
   * open 是还没结束的各层，从外到内：标签名，或 `#if`、`#each`。
   */
  nodes(open: string[] = []): Node[] {
    const out: Node[] = [];
    const parent = open.findLast((name) => !name.startsWith("#"));
    const mixed = parent === undefined || LAYOUT.has(parent);
    const inBlock = open.some((name) => name.startsWith("#"));
    while (this.pos < this.source.length) {
      if (this.take(COMMENT)) continue;
      if (this.atEndOf(open)) break;
      if (mixed && this.take(/\s*\n\s*\/\/[^\n]*/y)) continue;
      if (mixed && this.take(NEXT_STATEMENT)) {
        if (inBlock) out.push(...this.local());
        else ({ source: this.source, end: this.pos } = this.execute(this.pos));
        this.take(/[ \t]*;?(?:\s*\}|[ \t]*\/\/[^\n]*)?/y);
        continue;
      }
      const next = this.source.slice(this.pos, this.pos + 2);
      if (next[0] === "{") out.push(...this.braced(open));
      else if (/^<(?:[A-Za-z>]|$)/.test(next)) {
        const el = this.element(open);
        if (el) out.push(el);
      } else {
        const text = plainText(
          (this.take(mixed ? MIXED_TEXT : TEXT) ?? this.take(/<\/?[\w.-]*|[^]/y))![0],
        );
        if (text) out.push({ type: "text", value: text });
      }
    }
    return out;
  }

  /** 当前位置是不是某一层的结尾。多出来的结尾读掉，不影响后面。 */
  private atEndOf(open: string[]): boolean {
    const at = this.pos;
    if (this.take(HALF_CLOSE)) return true;
    const tag = this.take(CLOSE_TAG);
    const part = tag ? null : this.take(BLOCK_PART);
    if (!tag && !part) return false;
    const known = tag
      ? open.includes(kebab(tag[1] ?? ""))
      : open.some((o) => (part?.[3] ? o === `#${part[3]}` : o.startsWith("#")));
    if (known) this.pos = at;
    else this.report(at, `多余的 ${(tag ?? part)?.[0]}`);
    // 多余的结尾已经读掉，从新的位置重新判断。
    return known || (this.pos < this.source.length && this.atEndOf(open));
  }

  private element(open: string[]): ElementNode | null {
    const at = this.pos++;
    const written = this.take(NAME)?.[0] ?? "";
    const name = kebab(written);
    const props: Prop[] = [];
    const head = this.props(props, PROGRESSIVE[name] ?? []);
    if (head === UNFINISHED) {
      this.pos = this.source.length;
      // 图表的坐标轴由全部数据决定，先只画标题和轮廓。
      const early = name === "chart" ? this.writing : name in PROGRESSIVE;
      if (!early || !props.some(isData)) return null;
      return { type: "element", name: written, props: this.unfinished(props), children: [] };
    }
    const el: ElementNode = { type: "element", name: written, props, children: [] };
    if (head === "/>" || EMPTY.has(name)) return el;
    if (VERBATIM.has(name)) {
      el.children = this.verbatim(name);
      return el;
    }
    el.children = this.nodes([...open, name]);
    const end = this.pos;
    const close = this.take(CLOSE_TAG);
    if (close && kebab(close[1] ?? "") === name) return el;
    this.pos = end;
    if (end < this.source.length) this.report(at, `<${written}> 没有结束标签`);
    else if (this.writing && WHOLE.has(name)) return null;
    else el.props = this.unfinished(props);
    return el;
  }

  private unfinished = (props: Prop[]): Prop[] =>
    this.writing ? [...props, { name: "unfinished", value: true }] : props;

  /** 读属性，到 `>` 或 `/>` 为止。progressive 是没写完也能先用的属性。 */
  private props(out: Prop[], progressive: string[]): ">" | "/>" | typeof UNFINISHED {
    for (;;) {
      this.take(SPACE);
      if (this.pos >= this.source.length) return UNFINISHED;
      const end = this.take(/\/?>/y)?.[0];
      if (end) return end as ">" | "/>";
      if (this.source[this.pos] === "<") {
        this.report(this.pos, "标签漏写了 >");
        return ">";
      }
      const brace = this.take(/\{\s*(\.\.\.)?/y);
      if (brace) {
        const code = this.expression([], true);
        if (code === UNFINISHED) return UNFINISHED;
        if (code === WRONG) continue;
        // `{value}` 是 `value={value}` 的简写。
        if (brace[1]) out.push({ spread: code });
        else out.push({ name: this.source.slice(code.start, code.end), value: code });
        continue;
      }
      const name = this.take(NAME)?.[0];
      // 属性名里没有汉字，读到了说明前面漏写 `>`，这里已经是标签里的内容。
      if (!name && /[\u4e00-\u9fff]/.test(this.source[this.pos])) {
        this.report(this.pos, "标签漏写了 >");
        return ">";
      }
      if (!name) this.pos++;
      else if (this.take(/\s*=\s*/y)) {
        const from = this.pos;
        const value = this.propValue();
        if (typeof value !== "symbol") out.push({ name, value });
        else if (progressive.includes(name)) {
          // 没写完，或者中间有一条写错：前面写好的照样显示。
          const { pos } = this;
          out.push({ name, items: this.items(from) });
          this.pos = pos;
        }
        if (value === UNFINISHED) return UNFINISHED;
      } else out.push({ name, value: true });
    }
  }

  private propValue(): string | Code | typeof UNFINISHED | typeof WRONG {
    if (this.take(/\{/y)) return this.expression([], true);
    const quoted = this.take(/"([^"]*)"|'([^']*)'/y);
    if (quoted) return decode(quoted[1] ?? quoted[2]);
    const bare = this.take(/[^\s"'<>{}=]+(?=[\s>])/y);
    if (bare) return bare[0];
    if (/^(?:["'][^]*|[^\s"'<>{}=]*)$/.test(this.source.slice(this.pos))) return UNFINISHED;
    this.report(this.pos, "属性没有写值");
    return WRONG;
  }

  /** 从 at 开始的 `{[…` 还没写完，取出已经写完的几项。 */
  private items(at: number): Code[] {
    const out: Code[] = [];
    this.pos = at;
    if (!this.take(/\{\s*\[\s*/y)) return out;
    for (;;) {
      const r = readItem(this.source, this.pos, this.readTag);
      if (!r.ok) return out;
      this.pos = r.code.end;
      const more = this.take(/\s*,\s*/y);
      // 末尾的 `12` 可能还会写成 `120`；括号和引号收尾的才算写完。
      if (!more && !/[}\])"']/.test(this.source[this.pos - 1])) return out;
      out.push(r.code);
      if (!more) return out;
    }
  }

  /** `<code>` 里的内容照原样显示；整个内容就是一个 `{变量}` 时才当作表达式。 */
  private verbatim(name: string): Node[] {
    const from = this.pos;
    this.take(SPACE);
    if (this.take(/\{/y)) {
      const r = readExpression(this.source, this.pos, this.readTag);
      if (r.ok) {
        this.pos = r.code.end;
        if (this.take(/\s*\}\s*/y)) {
          const close = this.take(CLOSE_TAG);
          if (close || this.pos >= this.source.length) return [{ type: "code", code: r.code }];
        }
      }
    }
    const rest = this.source.slice(from);
    const close = closing(name).exec(rest);
    this.pos = close ? from + close.index + close[0].length : this.source.length;
    const raw = close ? rest.slice(0, close.index) : rest.replace(/<\/?[\w-]*$/, "");
    return [{ type: "text", value: decode(raw.replace(/^\n/, "").trimEnd()) }];
  }

  /** `{` 开头的内容：块、`{@const}` 或表达式。 */
  private braced(open: string[]): Node[] {
    const block = this.take(/\{\s*#(\w*)\s*/y);
    if (block?.[1] === "if") return this.ifBlock(open);
    if (block?.[1] === "each") return this.eachBlock(open);
    if (block) {
      // 不认识的块（如 `{#key}`）只显示里面的内容。
      this.expression(open);
      return [];
    }
    if (this.take(/\{\s*@?const\s+/y)) return this.constant(open);
    // 说明代码时常写到 `for {}`，空括号照原样显示。
    if (this.take(/\{\s*\}/y)) return [{ type: "text", value: "{}" }];
    this.pos++;
    const code = this.expression(open);
    return typeof code === "symbol" ? [] : [{ type: "code", code }];
  }

  private ifBlock(open: string[]): Node[] {
    const branches: { test: Code | null; children: Node[] }[] = [];
    let test: ReturnType<Markup["expression"]> | null = this.expression(open);
    while (test !== UNFINISHED) {
      const children = this.nodes([...open, "#if"]);
      if (test !== WRONG) branches.push({ test, children });
      const part = this.takeEnd("#if");
      if (!part || part[3]) break;
      test = part[1] ? this.expression(open) : null;
    }
    return [{ type: "if", branches }];
  }

  private eachBlock(open: string[]): Node[] {
    const at = this.pos;
    const list = readExpression(this.source, at, this.readTag);
    if (list.ok) this.pos = list.code.end;
    const as = list.ok && this.take(/\s+as\s+(\((?=[^()]*\)\s*\}))?/y);
    const item = as ? readPattern(this.source, this.pos, this.readTag) : undefined;
    if (item?.ok) this.pos = item.code.end;
    // 也认 `as (项, 序号)`。
    const tail = this.take(
      as && as[1]
        ? /\s*(?:,\s*([\w$]+)\s*)?\)\s*\}/y
        : /\s*(?:,\s*([\w$]+)\s*)?(?:\((?:[^()]|\([^()]*\))*\)\s*)?\}/y,
    );
    if (!tail) {
      if ((!list.ok && list.unfinished) || !this.source.includes("}", this.pos)) {
        this.pos = this.source.length;
        return [];
      }
      this.fail(at, "{#each} 写错了", open, false);
    }
    const children = this.nodes([...open, "#each"]);
    let part = this.takeEnd("#each");
    const writing = this.writing && !part && this.pos >= this.source.length;
    const otherwise = part && !part[3] ? this.nodes([...open, "#each"]) : [];
    if (part && !part[3]) part = this.takeEnd("#each");
    if (!tail || !list.ok || !item?.ok) return [];
    const { code } = list;
    return [
      { type: "each", list: code, item: item.code, index: tail[1], children, otherwise, writing },
    ];
  }

  /** 读掉属于这个块的后续部分；是外层的就留着。 */
  private takeEnd(block: "#if" | "#each") {
    const at = this.pos;
    const part = this.take(BLOCK_PART);
    if (part?.[3] && `#${part[3]}` !== block) {
      this.pos = at;
      return null;
    }
    return part;
  }

  /** 循环和条件里的 `const`：可能用到循环变量，所以留在原处，每一项各算各的。 */
  private local(): Node[] {
    const r = readStatement(this.source, this.pos, this.readTag);
    if (r.ok) {
      this.pos = r.code.end;
      return declarations(r).map((d) => ({ type: "const", ...d }));
    }
    if (!r.unfinished) this.report(r.at, r.message);
    const line = r.unfinished ? -1 : this.source.indexOf("\n", r.at);
    this.pos = line < 0 ? this.source.length : line;
    return [];
  }

  private constant(open: string[]): Node[] {
    const target = readPattern(this.source, this.pos, this.readTag);
    if (target.ok) this.pos = target.code.end;
    this.take(/\s*=\s*/y);
    const value = this.expression(open);
    if (!target.ok || typeof value === "symbol") return [];
    return [{ type: "const", target: target.code, bound: boundNames(target.node), value }];
  }

  /** 读表达式和后面的 `}`，开始时已经读掉 `{`。inTag 表示在标签的属性里。 */
  private expression(open: string[], inTag = false): Code | typeof UNFINISHED | typeof WRONG {
    const r = readExpression(this.source, this.pos, this.readTag);
    if (!r.ok && r.unfinished) {
      this.pos = this.source.length;
      return UNFINISHED;
    }
    if (!r.ok) return this.fail(r.at, r.message, open, inTag);
    this.pos = r.code.end;
    this.take(SPACE);
    if (this.take(/\}/y)) return r.code;
    // `{ok && <row>…` 里的标签正在输出，先显示已有的部分。
    if (this.pos >= this.source.length)
      return r.code.tags.at(-1)?.end === this.source.length ? r.code : UNFINISHED;
    if (inTag && this.sees(NEXT_IN_TAG, this.pos)) {
      this.report(this.pos, "漏写了 }");
      return r.code;
    }
    return this.fail(this.pos, "漏写了 }", open, inTag);
  }

  /** 表达式在 at 处写错了：记录下来，跳到能继续读的地方。 */
  private fail(at: number, message: string, open: string[], inTag: boolean): typeof WRONG {
    this.report(at, message);
    const { source } = this;
    // 错误常常在多余或漏写的 `}` 后面才被发现，从前一个 `}` 找起。
    const before = source.slice(0, at).trimEnd().length - 1;
    let i = source.indexOf("}", source[before] === "}" ? before : at);
    if (inTag) {
      while (i >= 0 && !this.sees(NEXT_IN_TAG, i + 1)) i = source.indexOf("}", i + 1);
      this.pos = i < 0 ? source.length : i + 1;
      return WRONG;
    }
    if (i >= 0 && !source.slice(at, i).includes("\n")) {
      this.pos = i + 1;
      return WRONG;
    }
    // 跨行的表达式很难判断到哪里结束，放弃这一层剩下的内容。
    const outer = open.at(-1);
    const end = outer === undefined ? -1 : source.slice(at).search(closing(outer));
    this.pos = end < 0 ? source.length : at + end;
    return WRONG;
  }

  private sees(pattern: RegExp, at: number) {
    pattern.lastIndex = at;
    return pattern.test(this.source);
  }

  /** 当前位置匹配就往前读；pattern 要带 `y` 标志。 */
  private take(pattern: RegExp) {
    pattern.lastIndex = this.pos;
    const m = pattern.exec(this.source);
    if (m) this.pos = pattern.lastIndex;
    return m;
  }
}

const isData = (p: Prop) => "items" in p || ("value" in p && typeof p.value === "object");

/** 一层的结尾：`</table-row>`、`</TableRow>` 或 `{/if}`。 */
const closing = (name: string) =>
  name.startsWith("#")
    ? new RegExp(`\\{\\s*/${name.slice(1)}\\s*\\}`)
    : new RegExp(`</\\s*${name.replaceAll("-", "-?")}\\s*>`, "i");
