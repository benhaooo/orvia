import type { ModuleDeclaration, Statement as Ast } from "acorn";

import { Markup } from "./markup";
import { readStatement } from "./script";
import type { Code, Node, Report } from "./tree";

export interface Statement {
  ast: Ast | ModuleDeclaration;
  code: Code;
}

export interface Program {
  /** 各处的位置都以它为准：可能和收到的源码不同，见 parseProgram。 */
  source: string;
  statements: Statement[];
  nodes: Node[];
}

const GAP = /(?:[\s;]|\/\/.*|\/\*[^]*?\*\/)*/y;
/** 模型有时照 React 的习惯写成完整的组件：`function App() {`、`const App = () => (`。 */
const COMPONENT =
  /(?:export\s+(?:default\s+)?)?(?:function\s+[A-Z]\w*\s*\(\s*\)\s*\{|const\s+[A-Z]\w*\s*=\s*\(\s*\)\s*=>\s*(?:\{|\(?\s*(?=<)))/y;
const LATER_COMPONENT =
  /\n(?:export\s+(?:default\s+)?)?(?:function\s+[A-Z]|const\s+[A-Z]\w*\s*=\s*\([^)]*\)\s*=>)/;
const RETURN = /return\b\s*\(?\s*(?=<)/y;

/** 语句和标签交替着写。全部语句执行完才算标签，所以标签里用到后面才声明的值也没关系。 */
export function parseProgram(received: string, writing: boolean, report: Report): Program {
  let source = received;
  const statements: Statement[] = [];
  const markup = (at: number) =>
    new Markup(source, at, report, writing, (from) => {
      const end = statement(from);
      return { source, end };
    });

  /** 读一条语句，返回接着读的位置。 */
  function statement(at: number): number {
    const r = readStatement(source, at, markup(at).readTag);
    if (r.ok) {
      statements.push({ ast: r.node, code: r.code });
      return r.code.end;
    }
    // 没有数据的格子，模型会写成 `{ name: "合计", rate: — }`，当作空值，免得整份数据作废。
    if (/[—–]/.test(source[r.at] ?? "")) {
      source = `${source.slice(0, r.at)}null${source.slice(r.at + 1)}`;
      return statement(at);
    }
    if (!r.unfinished) report(r.at, r.message);
    // 没写完的字符串会一直读到末尾，里面可能正好有像语句的内容，不能从中间接着读。
    if (r.unfinished && r.message.startsWith("Unterminated")) return source.length;
    return nextStatement(source, at);
  }

  let pos = 0;
  const take = (pattern: RegExp) => {
    pattern.lastIndex = pos;
    const matched = pattern.test(source);
    if (matched) pos = pattern.lastIndex;
    return matched;
  };
  /** 界面写在组件里：读完最外面那个标签就结束，后面是组件的 `);}`。 */
  let inComponent = false;
  for (;;) {
    take(GAP);
    if (pos >= source.length) return { source, statements, nodes: [] };
    const at = pos;
    if (take(COMPONENT)) {
      // 前面的组件可能是给最后一个组件用的零件，按普通函数处理。
      if (!LATER_COMPONENT.test(source.slice(pos))) {
        inComponent = true;
        continue;
      }
      pos = at;
    }
    if (take(RETURN)) inComponent = true;
    if (source[pos] !== "<" && source[pos] !== "{") {
      pos = statement(pos);
      continue;
    }
    if (inComponent) {
      const { node } = markup(pos).readTag(pos);
      return { source, statements, nodes: node ? [node] : [] };
    }
    const nodes = markup(pos).nodes();
    return { source, statements, nodes };
  }
}

/** 语句写错时跳到下一条：缩进相同、以声明或标签开头的行。 */
function nextStatement(source: string, at: number): number {
  const indent = /[ \t]*$/.exec(source.slice(0, at))?.[0] ?? "";
  const next = new RegExp(
    `\\n${indent}(?=(?:const|let|var|function|return|export)\\b|</?[A-Za-z]|\\{[#@])`,
    "g",
  );
  next.lastIndex = at;
  return next.test(source) ? next.lastIndex : source.length;
}
