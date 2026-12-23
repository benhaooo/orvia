import type { Program } from "./program";
import type { Code, ElementNode, Node } from "./tree";

export interface MissingState {
  name: string;
  setter: string;
  /** 用到它的控件，初始值从控件的属性推断。 */
  control: ElementNode;
  code: Code;
}

const IDENTIFIER = /^[A-Za-z_$][\w$]*$/;

/**
 * 找出忘了声明的状态：控件写了 `value={plan} onChange={setPlan}`，但前面没有 `useState`。
 * 不补上的话，这个控件点了没有反应。
 */
export function missingStates(program: Program, declared: Set<string>) {
  const found = new Map<string, MissingState>();
  for (const control of elements(program.nodes)) {
    const code = (name: string) => {
      const p = control.props.find((x) => "name" in x && x.name === name);
      return p && "value" in p && typeof p.value === "object" ? p.value : null;
    };
    const bare = (c: Code) => {
      const js = program.source.slice(c.start, c.end);
      return IDENTIFIER.test(js) ? js : null;
    };
    const current = code("checked") ?? code("value");
    const change = code("onChange");
    const name = current && bare(current);
    if (!name || !change || declared.has(name) || found.has(name)) continue;
    // `onChange={(v) => setPlan(v)}`
    const usual = `set${name[0].toUpperCase()}${name.slice(1)}`;
    const setter = bare(change) ?? (change.names.has(usual) ? usual : null);
    if (setter && !declared.has(setter)) found.set(name, { name, setter, control, code: current });
  }
  return found.values();
}

function* elements(nodes: Node[]): Generator<ElementNode> {
  for (const n of nodes) {
    if (n.type === "element") yield n;
    yield* elements(inside(n));
  }
}

function inside(n: Node): Node[] {
  switch (n.type) {
    case "element":
      return n.children;
    case "if":
      return n.branches.flatMap((b) => b.children);
    case "each":
      return [...n.children, ...n.otherwise];
    case "code":
      return n.code.tags.map((t) => t.node);
    case "text":
    case "const":
      return [];
  }
}
