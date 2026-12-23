/** 沙箱算出来的界面树。path 由各层下标组成，源码继续写长或条件切换时保持不变，用作 React 的 key 和事件地址。 */
export type UiNode =
  | { path: string; text: string }
  | {
      path: string;
      tag: string;
      props: Record<string, unknown>;
      /** 绑定了处理函数的属性名，例如 `onChange`。函数留在沙箱里，触发时把 path、属性名和值发回去。 */
      on: string[];
      children: UiNode[];
    };

/** 员工改过的状态：变量名 → 当前值。没动过的不在里面。 */
export type UiState = Record<string, unknown>;

export type UiOp =
  /** writing：源码还在输出。 */
  | { kind: "source"; source: string; writing?: boolean; state?: UiState }
  | { kind: "event"; path: string; prop: string; value?: unknown };

export type UiEffect =
  | { kind: "copy"; text: string }
  /** 把一句话放进输入框，由员工自己发送。 */
  | { kind: "ask"; text: string };

export interface UiReply {
  /** 这次没能算出界面时为 null，页面保留上一次的结果。 */
  tree: UiNode[] | null;
  state: UiState;
  /** 只有员工的操作才会产生，渲染过程中的调用会被忽略。 */
  effects: UiEffect[];
}
