import { Engine } from "./engine";
import type { Layout } from "./layout";
import { toneColor, type Theme } from "./theme";
import type { Act, AtlasData, Tick, Tone } from "./types";

const wait = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/**
 * 将请求事件编排为画布动画。同一 runId 的动作按串行队列执行：提问粒子抵达核心后再触发工具调用，工具返回后再送出回复。
 */
export class Director {
  private engine: Engine | null = null;
  private graph: Layout | null = null;
  private data: AtlasData | null = null;
  private chains = new Map<
    string,
    { p: Promise<void>; userId: string | null; entry?: string; name?: string }
  >();

  constructor(
    private theme: Theme,
    private readonly onTick: (t: Omit<Tick, "key">) => void,
  ) {}

  /** 在画布上创建引擎。卸载时调用返回的 Engine 的 stop()。 */
  mount(canvas: HTMLCanvasElement, overlay: HTMLCanvasElement): Engine {
    this.engine = new Engine(canvas, overlay, this.theme);
    return this.engine;
  }

  update(data: AtlasData | null, graph: Layout | null) {
    this.data = data;
    this.graph = graph;
  }

  setTheme(theme: Theme) {
    this.theme = theme;
    this.engine?.setTheme(theme);
  }

  clear() {
    this.chains.clear();
  }

  play(a: Act, at: Date) {
    let chain = this.chains.get(a.runId);
    if (!chain || a.type === "run") {
      chain = {
        p: Promise.resolve(),
        userId: a.userId,
        entry: a.type === "run" ? a.entry : undefined,
        name: a.type === "run" ? a.userName : undefined,
      };
      this.chains.set(a.runId, chain);
    }
    const c = chain;
    c.p = c.p
      .then(() => Promise.race([this.animate(a, at, c), wait(4500)]))
      .catch(() => {})
      .finally(() => {
        if (a.type === "done") this.chains.delete(a.runId);
      });
  }

  private color(tone: Tone) {
    return toneColor(this.theme, tone);
  }

  private animate(
    a: Act,
    at: Date,
    c: { userId: string | null; entry?: string; name?: string },
  ): Promise<void> {
    const { engine, graph: g, data } = this;
    if (!engine || !g || !data) return Promise.resolve();
    const person =
      c.userId && g.byId.has(`p:${c.userId}`)
        ? `p:${c.userId}`
        : g.byId.has("p:others")
          ? "p:others"
          : null;
    const who =
      c.name ??
      (c.userId ? (data.names[c.userId] ?? g.byId.get(`p:${c.userId}`)?.label) : undefined) ??
      "成员";
    const entry = c.entry ? `e:${c.entry}` : null;

    if (a.type === "run") {
      const path = [person, entry, "core"].filter((x): x is string => !!x);
      this.onTick({
        at,
        who,
        what: `通过${g.byId.get(entry ?? "")?.label ?? "飞书"}提问`,
        tone: "request",
      });
      return new Promise((done) => {
        engine.ripple(path[0], this.color("request"), 0.5);
        engine.send(path, this.color("request"), {
          onArrive: (id, last) => {
            if (!last) return engine.ripple(id, this.color("request"), 0.5);
            engine.pulseCore(0.9);
            done();
          },
        });
      });
    }

    if (a.type === "tool") {
      const res = data.resources.find((r) => r.tools.includes(a.tool));
      if (!res || !g.byId.has(`r:${res.id}`)) {
        engine.pulseCore(0.35);
        return wait(250);
      }
      const node = `r:${res.id}`;
      const label = data.toolLabels[a.tool] ?? a.tool;
      const tone: Tone = a.ok ? "call" : "error";
      this.onTick({ at, who, what: label + (a.ok ? "" : "（失败）"), tone });
      return new Promise((done) => {
        engine.send(["core", node], this.color("call"), {
          onArrive: (_id, last) => {
            if (!last) return;
            engine.ripple(node, this.color(tone), 1);
            engine.float(node, `${who} · ${label}`, this.color(tone));
            engine.send([node, "core"], this.color(tone), {
              size: 0.8,
              onArrive: (_i, l) => l && engine.pulseCore(0.4),
            });
            setTimeout(done, 380);
          },
        });
      });
    }

    const ok = a.status === "succeeded";
    if (!ok && a.status !== "aborted")
      this.onTick({ at, who, what: "这次没有完成", tone: "error" });
    const path = ["core", entry, person].filter((x): x is string => !!x);
    const color = this.color(ok ? "reply" : "error");
    if (path.length > 1)
      engine.send(path, color, { onArrive: (id, last) => last && engine.ripple(id, color, 0.8) });
    return Promise.resolve();
  }
}
