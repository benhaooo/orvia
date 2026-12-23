import type { UiEffect, UiNode, UiOp, UiReply, UiState } from "../types";

/**
 * 界面里的程序由模型写成，可能受到它读过的文档影响，所以当作不可信代码隔离执行：
 * - iframe 只给 `allow-scripts`，来源与主站不同，读不到主站的 cookie、存储和页面；
 * - CSP 禁掉全部网络请求，数据发不出去；Worker 会继承这条策略；
 * - 程序在 Worker 里跑，死循环不会卡住页面，超时可以直接终止。
 * 能传出来的只有界面树、状态，以及复制和填输入框这两种请求。
 */
const FRAME = `<!doctype html>
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; worker-src blob:">
<script>
let worker;
addEventListener("message", (e) => {
  if (e.source !== parent) return;
  worker?.terminate();
  worker = new Worker(URL.createObjectURL(new Blob([e.data], { type: "text/javascript" })));
  worker.postMessage(null, [e.ports[0]]);
});
</script>`;

/** 第一次执行还要等 iframe 和 Worker 启动。 */
const BOOT_MS = 10_000;
const RUN_MS = 2_500;
/** 状态都存在页面这边，沙箱空闲后可以关掉，下次操作时再启动。会话里界面多时，不用一直占着线程和内存。 */
const IDLE_MS = 30_000;

export interface SandboxEvents {
  onTree: (tree: UiNode[]) => void;
  /** 员工改了值。tree 是按这些值算出来的界面。 */
  onState: (state: UiState, tree: UiNode[]) => void;
  onEffect: (effect: UiEffect) => void;
  /** 界面显示不出来：从没算出过结果，或执行超时。 */
  onFail: () => void;
}

export class Sandbox {
  private frame: HTMLIFrameElement | null = null;
  private port: MessagePort | null = null;
  private timer: number | undefined;
  private busy: UiOp | null = null;
  private queue: UiOp[] = [];
  private source = "";
  private writing = false;
  private tree: UiNode[] | null = null;

  constructor(
    private state: UiState,
    private readonly events: SandboxEvents,
  ) {}

  /** writing：源码还在输出。 */
  write(source: string, writing: boolean) {
    if (source === this.source && writing === this.writing) return;
    this.source = source;
    this.writing = writing;
    this.push({ kind: "source", source, writing });
  }

  fire(path: string, prop: string, value?: unknown) {
    this.push({ kind: "event", path, prop, value });
  }

  dispose() {
    clearTimeout(this.timer);
    this.port?.close();
    this.frame?.remove();
    this.port = this.frame = this.busy = null;
    this.queue = [];
  }

  /** 同一时间只执行一个操作。源码和拖动滑块产生得比执行快时，排队的同类操作只留最新一个。 */
  private push(op: UiOp) {
    const last = this.queue.at(-1);
    if (last && sameTarget(last, op)) this.queue.pop();
    this.queue.push(op);
    this.next();
  }

  private next() {
    if (this.busy) return;
    const op = this.queue.shift();
    clearTimeout(this.timer);
    if (!op) {
      this.timer = window.setTimeout(() => this.dispose(), IDLE_MS);
      return;
    }
    this.busy = op;
    if (this.port) this.run(op);
    else this.boot(op);
  }

  private run(op: UiOp) {
    this.timer = window.setTimeout(() => this.timeout(op), RUN_MS);
    this.port?.postMessage(op);
  }

  private boot(op: UiOp) {
    const frame = document.createElement("iframe");
    frame.setAttribute("sandbox", "allow-scripts");
    frame.srcdoc = FRAME;
    frame.hidden = true;
    this.frame = frame;
    this.timer = window.setTimeout(() => this.timeout(op), BOOT_MS);
    frame.addEventListener("load", () => {
      // 编译器带着 JavaScript 解析器，比较大，回复里有界面时才下载。
      import("./worker.ts?script").then(
        ({ default: code }) => this.start(frame, code, op),
        () => this.frame === frame && this.timeout(op),
      );
    });
    document.body.append(frame);
  }

  private start(frame: HTMLIFrameElement, code: string, op: UiOp) {
    // 下载期间已经关掉了。
    if (this.frame !== frame) return;
    const { port1, port2 } = new MessageChannel();
    this.port = port1;
    port1.addEventListener("message", (e: MessageEvent<UiReply>) => this.receive(e.data));
    port1.start();
    // srcdoc 的来源是 null，无法写成具体的 targetOrigin。
    frame.contentWindow?.postMessage(code, "*", [port2]);
    // 新启动的沙箱里什么都没有，先恢复界面，再处理员工的操作。
    if (op.kind === "event") this.queue.unshift(op);
    this.busy = {
      kind: "source",
      source: this.source,
      writing: this.writing,
      state: this.state,
    };
    port1.postMessage(this.busy);
  }

  private receive(reply: UiReply) {
    const op = this.busy;
    if (!op) return;
    this.busy = null;
    if (reply.tree) {
      this.tree = reply.tree;
      this.events.onTree(reply.tree);
    } else if (!this.tree) this.events.onFail();
    if (JSON.stringify(reply.state) !== JSON.stringify(this.state)) {
      this.state = reply.state;
      this.events.onState(reply.state, this.tree ?? []);
    }
    // 复制和填输入框只能由员工的点击引起。沙箱里也有同样的限制，但那里的代码不可信。
    if (op.kind === "event") for (const effect of reply.effects) this.events.onEffect(effect);
    this.next();
  }

  /** 操作超时：丢掉这次操作，下次再从最后的状态恢复。执行源码本身就超时，说明这个界面跑不起来。 */
  private timeout(op: UiOp) {
    this.dispose();
    if (op.kind === "source") this.events.onFail();
  }
}

const sameTarget = (a: UiOp, b: UiOp) =>
  a.kind === "source"
    ? b.kind === "source"
    : b.kind === "event" && a.path === b.path && a.prop === b.prop && b.prop === "onChange";
