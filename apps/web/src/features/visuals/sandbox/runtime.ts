// 在 Worker 里执行编译后的界面程序：保存状态，把界面树变成可以传出沙箱的数据。

import { compile } from "../compiler";
import type { UiEffect, UiNode, UiOp, UiReply, UiState } from "../types";

interface Slot {
  value: unknown;
  /** 员工改过。改过的值一直保留；没改过的在源码变化后重新取初始值，因为流式输出中途的初始值可能还没写完。 */
  touched: boolean;
  revision: number;
}

interface Element {
  tag: string;
  props: Record<string, unknown>;
  children: unknown[];
}

type Handler = (value?: unknown) => unknown;
type Component = (props: Record<string, unknown>) => unknown;

const MAX_NODES = 3000;
const MAX_DEPTH = 60;
const elements = new WeakSet<object>();

export function createRuntime() {
  const slots = new Map<string, Slot>();
  let handlers = new Map<string, Handler>();
  let program: (() => unknown) | null = null;
  let revision = 0;
  let effects: UiEffect[] = [];
  /** 只在执行员工触发的处理函数时为 true：渲染过程中不许改状态，也不许复制或填输入框。 */
  let handling = false;
  let unnamed = 0;

  function state(name: string, initial: () => unknown) {
    let slot = slots.get(name);
    if (!slot || (!slot.touched && slot.revision !== revision)) {
      const value = safe(initial, undefined);
      slot = { value: typeof value === "function" ? value() : value, touched: false, revision };
      slots.set(name, slot);
    }
    const current = slot;
    const set = (next: unknown) => {
      if (!handling) return;
      const value = typeof next === "function" ? (next as Handler)(current.value) : next;
      if (Object.is(value, current.value)) return;
      current.value = value;
      current.touched = true;
    };
    return [current.value, set];
  }

  const effect = (kind: UiEffect["kind"]) => (text: unknown) => {
    if (handling && (typeof text === "string" || typeof text === "number"))
      effects.push({ kind, text: String(text) });
  };
  /** 界面程序能用到的全部名字，下划线开头的由编译器生成。 */
  const scope = {
    // 编译器没能识别成带名字的声明时才会直接调用，按调用顺序记，不对外报告。
    useState: (initial: unknown) => state(`#${unnamed++}`, () => initial),
    useMemo: (compute: () => unknown) => compute(),
    useCallback: (fn: unknown) => fn,
    copy: effect("copy"),
    ask: effect("ask"),
    __h: createElement,
    __safe: (evaluate: () => unknown) => safe(evaluate, undefined),
    __state: state,
    __each: each,
    __initial: initialValue,
  };

  function render(): UiNode[] | null {
    if (!program) return null;
    unnamed = 0;
    const next = new Map<string, Handler>();
    try {
      const tree = serialize(program(), next);
      handlers = next;
      return tree;
    } catch {
      return null;
    }
  }

  function touched(): UiState {
    const out: UiState = {};
    for (const [name, slot] of slots) if (slot.touched && name[0] !== "#") out[name] = slot.value;
    return plain(out) as UiState;
  }

  return function run(op: UiOp): UiReply {
    effects = [];
    if (op.kind === "source") {
      revision++;
      for (const [name, value] of Object.entries(op.state ?? {}))
        slots.set(name, { value, touched: true, revision });
      // oxlint-disable-next-line typescript/no-implied-eval -- 执行模型写的程序正是这个 Worker 的用途；它没有网络、没有页面，来源也与主站不同
      const execute = new Function(...Object.keys(scope), compile(op.source, op.writing).code) as (
        ...args: unknown[]
      ) => unknown;
      program = () => execute(...Object.values(scope));
    } else {
      handling = true;
      safe(() => handlers.get(`${op.path}:${op.prop}`)?.(op.value), undefined);
      handling = false;
    }
    return { tree: render(), state: touched(), effects };
  };
}

function safe<T>(evaluate: () => T, fallback: T): T {
  try {
    return evaluate();
  } catch {
    return fallback;
  }
}

function createElement(
  tag: string | Component,
  props: Record<string, unknown>,
  children: unknown[],
): unknown {
  if (typeof tag === "function") return safe(() => tag({ ...props, children }), null);
  if (!tag) return children;
  const el: Element = { tag, props, children };
  elements.add(el);
  return el;
}

function each(
  list: () => unknown,
  item: (value: unknown, index: number) => unknown,
  otherwise: () => unknown,
  onlyFirst: boolean,
) {
  const items = safe(() => Array.from(list() as Iterable<unknown>), []);
  if (items.length === 0) return otherwise();
  return (onlyFirst ? items.slice(0, 1) : items).map((value, i) =>
    safe(() => item(value, i), null),
  );
}

/** 忘了声明的状态取什么初始值：开关是关，选项取第一个，滑块取最小值。 */
function initialValue(control: unknown) {
  const { tag, props } = control as Element;
  if ("checked" in props || tag === "checkbox" || tag === "switch") return false;
  if (Array.isArray(props.options)) {
    const [first] = props.options as unknown[];
    return typeof first === "object" && first && "value" in first ? first.value : first;
  }
  return props.min ?? "";
}

function serialize(root: unknown, handlers: Map<string, Handler>): UiNode[] {
  let left = MAX_NODES;
  const visit = (value: unknown, path: string, depth: number, out: UiNode[]) => {
    if (value == null || typeof value === "boolean" || depth > MAX_DEPTH || left <= 0) return;
    if (Array.isArray(value)) {
      value.forEach((v, i) => visit(v, `${path}.${i}`, depth + 1, out));
      return;
    }
    if (typeof value === "string" || typeof value === "number") {
      left--;
      if (value !== "") out.push({ path, text: String(value) });
      return;
    }
    if (typeof value !== "object" || !elements.has(value)) return;
    left--;
    const el = value as Element;
    const props: Record<string, unknown> = {};
    const on: string[] = [];
    for (const [name, prop] of Object.entries(el.props)) {
      if (typeof prop === "function") {
        handlers.set(`${path}:${name}`, prop as Handler);
        on.push(name);
      } else props[name] = plain(prop);
    }
    const children: UiNode[] = [];
    el.children.forEach((c, i) => visit(c, `${path}.${i}`, depth + 1, children));
    out.push({ path, tag: el.tag, props, on, children });
  };
  const out: UiNode[] = [];
  visit(root, "0", 0, out);
  return out;
}

/** 只留下能用 JSON 表示的内容，保证结果可以传出沙箱。 */
const plain = (value: unknown): unknown =>
  safe(
    () => (value === undefined ? undefined : JSON.parse(JSON.stringify(value) ?? "null")),
    undefined,
  );
