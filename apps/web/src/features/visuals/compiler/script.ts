// 解析源码里的 JavaScript。语法交给 acorn，这里只加上「表达式的位置可以写标签」。

import {
  Parser,
  tokTypes,
  type ModuleDeclaration,
  type Options,
  type Pattern,
  type Statement,
} from "acorn";

import type { Code, ElementNode } from "./tree";

/** 从 `<` 开始解析一个标签；标签头还没写完时 node 为 null。 */
export type TagReader = (at: number) => { node: ElementNode | null; end: number };

type Ast = { start: number; end: number };
type AnyStatement = Statement | ModuleDeclaration;

/** acorn 的类型声明只有公开接口；下面这些成员供插件使用，类型声明里没有。 */
interface Internals {
  type: unknown;
  value: unknown;
  start: number;
  end: number;
  pos: number;
  lastTokEnd: number;
  exprAllowed: boolean;
  next(): void;
  nextToken(): void;
  raise(at: number, message: string): never;
  startNodeAt(at: number): Ast;
  finishNode(node: Ast, type: string): Ast;
  parseExpression(): Ast;
  parseMaybeAssign(): Ast;
  canInsertSemicolon(): boolean;
  parseBindingAtom(): Pattern;
  parseStatement(context: null, topLevel: boolean): AnyStatement;
  parseExprAtom(...args: unknown[]): Ast;
  parseExprOp(left: Ast, ...args: unknown[]): Ast;
}
const Base = Parser as unknown as new (
  options: Options,
  input: string,
  at: number,
) => Parser & Internals;

class ScriptParser extends Base {
  readonly tags: Code["tags"] = [];
  readonly names: Set<string>;

  constructor(
    source: string,
    at: number,
    private readonly readTag: TagReader,
  ) {
    const names = new Set<string>();
    super(
      {
        ecmaVersion: 2022,
        sourceType: "module",
        allowAwaitOutsideFunction: false,
        // 不保留括号的话，`(a)` 的位置不含两边的括号，后面会接着从 `)` 读起。
        preserveParens: true,
        onToken: (t) => t.type === tokTypes.name && names.add(source.slice(t.start, t.end)),
      },
      source,
      at,
    );
    this.names = names;
  }

  private atTag() {
    return (
      this.type === tokTypes.relational &&
      this.value === "<" &&
      /[A-Za-z>]/.test(this.input[this.start + 1] ?? "")
    );
  }

  override parseExprAtom(...args: unknown[]) {
    if (!this.atTag()) return super.parseExprAtom(...args);
    const { start } = this;
    const { node, end } = this.readTag(start);
    this.end = this.pos = end;
    if (!node) this.raise(end, "标签没写完");
    this.tags.push({ start, end, node });
    this.exprAllowed = false;
    this.next();
    return this.finishNode(this.startNodeAt(start), "Tag");
  }

  /** 语句后面可以不换行、不写分号，直接接着写标签。 */
  override canInsertSemicolon() {
    return super.canInsertSemicolon() || this.atTag();
  }

  // 声明后面换行写 `<box>`，或者同一行接着写 `<text size="sm">`，都是开始写标签，不是「小于」：`const a = b` 不带分号时，acorn 会把两行连成一个比较。
  override parseExprOp(left: Ast, ...args: unknown[]) {
    const newLine = this.input.slice(this.lastTokEnd, this.start).includes("\n");
    const tag = /^<[A-Za-z][\w-]*(?:\s+[\w-]+=["{]|\s*\/?>)/.test(this.input.slice(this.start));
    return (newLine || tag) && this.atTag() ? left : super.parseExprOp(left, ...args);
  }
}

export type Read<T> =
  | { ok: true; node: T; code: Code }
  /** unfinished：读到源码末尾还不完整，流式输出时很常见；否则是在 at 处写错了。 */
  | { ok: false; unfinished: boolean; at: number; message: string };

function read<T extends Ast>(
  source: string,
  at: number,
  readTag: TagReader,
  parse: (p: ScriptParser) => T,
): Read<T> {
  const p = new ScriptParser(source, at, readTag);
  try {
    p.nextToken();
    const node = parse(p);
    const { start, end } = node;
    return { ok: true, node, code: { start, end, tags: p.tags, names: p.names } };
  } catch (e) {
    if (!(e instanceof SyntaxError)) throw e;
    // raisedAt 是读到哪里才报错的：字符串没写完时，pos 指向字符串开头，raisedAt 在源码末尾。
    const { pos, raisedAt, message } = e as SyntaxError & { pos: number; raisedAt: number };
    return { ok: false, unfinished: raisedAt >= source.length, at: pos, message };
  }
}

export const readExpression = (source: string, at: number, readTag: TagReader) =>
  read(source, at, readTag, (p) => p.parseExpression());

/** 一条声明里的各个变量，用于循环和条件里的 `const`；不是声明时为空。 */
export const declarations = ({ node, code }: { node: AnyStatement; code: Code }) =>
  node.type === "VariableDeclaration"
    ? node.declarations.flatMap(({ id, init }) =>
        init ? [{ target: part(code, id), bound: boundNames(id), value: part(code, init) }] : [],
      )
    : [];

const part = (code: Code, { start, end }: Ast): Code => ({ ...code, start, end });

/** 数组里的一项：和表达式的区别是遇到逗号就结束。 */
export const readItem = (source: string, at: number, readTag: TagReader) =>
  read(source, at, readTag, (p) => p.parseMaybeAssign());

/** 赋值的左边：变量名，或 `{a, b}`、`[a, b]`。 */
export const readPattern = (source: string, at: number, readTag: TagReader) =>
  read(source, at, readTag, (p) => p.parseBindingAtom());

export const readStatement = (source: string, at: number, readTag: TagReader) =>
  read(source, at, readTag, (p) => p.parseStatement(null, true));

/** 赋值左边声明的名字。 */
export function boundNames(p: Pattern): string[] {
  switch (p.type) {
    case "Identifier":
      return [p.name];
    case "ObjectPattern":
      return p.properties.flatMap((x) => boundNames(x.type === "Property" ? x.value : x));
    case "ArrayPattern":
      return p.elements.flatMap((x) => (x ? boundNames(x) : []));
    case "AssignmentPattern":
      return boundNames(p.left);
    case "RestElement":
      return boundNames(p.argument);
    case "MemberExpression":
      return [];
  }
}
