import type { VariableDeclaration } from "acorn";

import type { Program, Statement } from "./program";
import { boundNames } from "./script";
import { missingStates } from "./states";
import { kebab } from "./text";
import type { Code, ElementNode, Node, Prop } from "./tree";

/**
 * 生成函数体，返回界面树。用到的 `__h`、`__safe`、`__state` 等名字由运行时提供。
 * 模型写的每一段表达式都单独用 `__safe` 包住：一处算不出来，只影响那一处。
 */
export const generate = (program: Program) => new Generator(program.source).program(program);

interface Line {
  js: string;
  code: Code;
}

class Generator {
  private readonly declared = new Set<string>();

  constructor(private readonly source: string) {}

  program(program: Program): string {
    const lines = program.statements.flatMap((s) => this.statement(s));
    for (const { name, setter, control, code } of missingStates(program, this.declared)) {
      if (!this.declare([name, setter])) continue;
      const js = `const [${name}, ${setter}] = __state(${JSON.stringify(name)}, () => __initial(${this.element({ ...control, children: [] })}));`;
      // 放在第一条用到它的语句前面。
      const user = lines.findIndex((l) => l.code.names.has(name));
      lines.splice(user < 0 ? lines.length : user, 0, { js, code });
    }
    const body = lines.map((l) => l.js).join("\n");
    // 多包一层函数：模型声明的名字即使和运行时提供的重名，也只是遮住它，不会变成语法错误。
    return `return (() => {\n${body}\nreturn ${this.list(program.nodes)};\n})();`;
  }

  /** 重复声明会让整段程序无法执行，只保留第一次。 */
  private declare(names: string[]): boolean {
    if (names.some((n) => this.declared.has(n))) return false;
    for (const n of names) this.declared.add(n);
    return true;
  }

  private statement({ ast, code }: Statement): Line[] {
    const node =
      ast.type === "ExportNamedDeclaration" || ast.type === "ExportDefaultDeclaration"
        ? ast.declaration
        : ast;
    if (!node || node.type === "ImportDeclaration") return [];
    if (node.type === "VariableDeclaration") return this.variables(node, code);
    const js = this.script(node, code.tags);
    if (node.type === "FunctionDeclaration" || node.type === "ClassDeclaration")
      return node.id && this.declare([node.id.name]) ? [{ js, code }] : [];
    return [{ js: `__safe(() => { ${js} });`, code }];
  }

  private variables(node: VariableDeclaration, code: Code): Line[] {
    return node.declarations.flatMap(({ id, init }) => {
      const names = boundNames(id);
      if (!this.declare(names)) return [];
      if (!init) return [{ js: `let ${names.join(", ")};`, code }];
      const target = this.source.slice(id.start, id.end);
      const [state] = id.type === "ArrayPattern" ? id.elements : [];
      if (state?.type === "Identifier" && init.type === "CallExpression") {
        const { callee } = init;
        const called = callee.type === "MemberExpression" ? callee.property : callee;
        if (called.type === "Identifier" && called.name === "useState") {
          const [initial] = init.arguments;
          const js = initial ? this.script(initial, code.tags) : "undefined";
          const name = JSON.stringify(state.name);
          return [{ js: `const ${target} = __state(${name}, () => (${js}));`, code }];
        }
      }
      return [{ js: assign(node.kind, target, names, this.script(init, code.tags)), code }];
    });
  }

  /** 取出一段 JavaScript，把里面的标签换成生成的代码。 */
  private script({ start, end }: { start: number; end: number }, tags: Code["tags"]): string {
    let out = "";
    let at = start;
    for (const tag of tags) {
      if (tag.start < start || tag.end > end) continue;
      out += this.source.slice(at, tag.start) + this.element(tag.node);
      at = tag.end;
    }
    return out + this.source.slice(at, end);
  }

  private value = (code: Code) => `__safe(() => (${this.script(code, code.tags)}))`;

  /** 位置和源码里的顺序一一对应，运行时用下标组成每个节点的路径。 */
  private list(nodes: Node[]): string {
    const constants: string[] = [];
    const seen = new Set<string>();
    const items: string[] = [];
    for (const n of nodes) {
      if (n.type !== "const") items.push(this.item(n));
      else if (!n.bound.some((name) => seen.has(name))) {
        for (const name of n.bound) seen.add(name);
        const target = this.source.slice(n.target.start, n.target.end);
        constants.push(assign("const", target, n.bound, this.script(n.value, n.value.tags)));
      }
    }
    const all = `[${items.join(", ")}]`;
    return constants.length > 0 ? `(() => { ${constants.join(" ")} return ${all}; })()` : all;
  }

  private item(n: Exclude<Node, { type: "const" }>): string {
    switch (n.type) {
      case "text":
        return JSON.stringify(n.value);
      case "code":
        return this.value(n.code);
      case "element":
        return this.element(n);
      case "if": {
        const branches = n.branches.map(
          ({ test, children }) => `${test ? this.value(test) : "true"} ? ${this.list(children)} : `,
        );
        return `(${branches.join("")}null)`;
      }
      case "each": {
        const item = this.source.slice(n.item.start, n.item.end);
        const list = `() => (${this.script(n.list, n.list.tags)})`;
        const each = `(${n.index ? `${item}, ${n.index}` : item}) => ${this.list(n.children)}`;
        return `__each(${list}, ${each}, () => ${this.list(n.otherwise)}, ${n.writing})`;
      }
    }
  }

  private element({ name, props, children }: ElementNode): string {
    // 大写开头又声明过的，是模型自己写的组件。
    const own = /^[A-Z]/.test(name) && this.declared.has(name);
    const tag = own ? name : JSON.stringify(kebab(name));
    const attributes = props.map((p) => this.prop(p)).join(", ");
    return `__h(${tag}, { ${attributes} }, ${this.list(children)})`;
  }

  private prop(p: Prop): string {
    if ("spread" in p) return `...${this.value(p.spread)}`;
    if ("items" in p)
      return `${JSON.stringify(p.name)}: [${p.items.map((c) => this.value(c)).join(", ")}]`;
    const js = typeof p.value === "object" ? this.value(p.value) : JSON.stringify(p.value);
    return `${JSON.stringify(p.name)}: ${js}`;
  }
}

function assign(kind: string, target: string, names: string[], js: string): string {
  if (target === names[0]) return `${kind} ${target} = __safe(() => (${js}));`;
  // 解构可能因为右边是空值而失败，所以先声明，再在 __safe 里赋值。
  return `let ${names.join(", ")}; __safe(() => { (${target} = (${js})); });`;
}
