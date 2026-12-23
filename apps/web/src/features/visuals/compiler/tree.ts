/** 源码里的一段 JavaScript，用位置表示。里面可以再写标签（`rows.map(r => <row/>)`），标签单独解析。 */
export interface Code {
  start: number;
  end: number;
  tags: { start: number; end: number; node: ElementNode }[];
  /** 出现过的标识符，包括属性名，只用来判断有没有可能用到某个变量。 */
  names: Set<string>;
}

/** `true` 是只写了属性名，例如 `<table-row header>`。 */
export type Prop =
  | { name: string; value: string | true | Code }
  /** 数组还没写完，items 是已经写完的几项。 */
  | { name: string; items: Code[] }
  | { spread: Code };

export interface ElementNode {
  type: "element";
  /** 源码里写的名字，`<>` 是空字符串。 */
  name: string;
  props: Prop[];
  children: Node[];
}

export interface EachNode {
  type: "each";
  list: Code;
  item: Code;
  index?: string;
  children: Node[];
  /** 列表为空时显示。 */
  otherwise: Node[];
  /** 循环体还没写完。这时只画第一项，否则每一项都在变高，下面的会一直被往下推。 */
  writing: boolean;
}

export type Node =
  | ElementNode
  | EachNode
  | { type: "text"; value: string }
  | { type: "code"; code: Code }
  /** test 为 null 是 `{:else}`。 */
  | { type: "if"; branches: { test: Code | null; children: Node[] }[] }
  /** bound 是 target 里声明的名字；target 可以是 `{a, b}`。 */
  | { type: "const"; target: Code; bound: string[]; value: Code };

export interface Problem {
  line: number;
  message: string;
}

/** 记下写错的地方。编译不会因此中断，只是那一处不显示。 */
export type Report = (at: number, message: string) => void;
