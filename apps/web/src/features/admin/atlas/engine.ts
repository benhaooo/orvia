// Canvas layer of the 全景 view: the dotted paper, links, the orbit around the core, pulses travelling along links,
// ripples and floating labels. Nodes are DOM elements on top (crisp text, clickable); this only needs their positions.
// Colours come from the design tokens (theme.ts), so it follows light and dark.

import { rgba, type Theme } from "./theme";

export type NodeKind = "person" | "entry" | "core" | "resource";

export interface GNode {
  id: string;
  kind: NodeKind;
  x: number;
  y: number;
  /** Rough radius of the DOM node, so effects sit around it. */
  r: number;
  /** Half width / height for rectangular nodes (cards, pills): ripples follow their outline. */
  hw?: number;
  hh?: number;
  ghost?: boolean;
}

export interface GEdge {
  from: string;
  to: string;
  /** 0..1, drawn heavier with more traffic. */
  weight: number;
  ghost?: boolean;
}

interface Pt {
  x: number;
  y: number;
}
interface Curve {
  p0: Pt;
  c1: Pt;
  c2: Pt;
  p1: Pt;
  len: number;
}
interface Particle {
  path: string[];
  seg: number;
  t: number;
  curves: Curve[];
  color: string;
  size: number;
  onArrive?: (nodeId: string, last: boolean) => void;
}
interface Ripple {
  node: string;
  born: number;
  color: string;
  strength: number;
}
interface Float {
  node: string;
  text: string;
  color: string;
  born: number;
  slot: number;
}

const FLOAT_MS = 2600;
const RIPPLE_MS = 1000;
const GRID = 22;

export class Engine {
  private ctx: CanvasRenderingContext2D;
  private top: CanvasRenderingContext2D;
  private theme: Theme;
  private w = 0;
  private h = 0;
  private dpr = 1;
  private paper: HTMLCanvasElement | null = null;
  private nodes = new Map<string, GNode>();
  private edges: (GEdge & Curve)[] = [];
  private vertical = false;
  private particles: Particle[] = [];
  private ripples: Ripple[] = [];
  private floats: Float[] = [];
  private heat = new Map<string, number>();
  private coreEnergy = 0;
  private focus: { nodes: Set<string>; edges: Set<string> } | null = null;
  private satellites = 1;
  private raf = 0;
  private last = performance.now();

  /** `overlay` sits above the DOM nodes: floating labels must never hide behind a node. */
  constructor(
    private readonly canvas: HTMLCanvasElement,
    private readonly overlay: HTMLCanvasElement,
    theme: Theme,
  ) {
    this.ctx = canvas.getContext("2d")!;
    this.top = overlay.getContext("2d")!;
    this.theme = theme;
  }

  start() {
    const loop = (now: number) => {
      const dt = Math.min(0.05, (now - this.last) / 1000);
      this.last = now;
      this.step(dt);
      this.draw(now);
      this.raf = requestAnimationFrame(loop);
    };
    this.raf = requestAnimationFrame(loop);
  }

  stop() {
    cancelAnimationFrame(this.raf);
  }

  setTheme(theme: Theme) {
    this.theme = theme;
    this.paper = null;
  }

  resize(w: number, h: number) {
    this.dpr = Math.min(2, window.devicePixelRatio || 1);
    this.w = w;
    this.h = h;
    for (const c of [this.canvas, this.overlay]) {
      c.width = Math.round(w * this.dpr);
      c.height = Math.round(h * this.dpr);
      c.style.width = `${w}px`;
      c.style.height = `${h}px`;
    }
    this.paper = null;
  }

  setGraph(nodes: GNode[], edges: GEdge[], vertical: boolean, satellites: number) {
    this.nodes = new Map(nodes.map((n) => [n.id, n]));
    this.vertical = vertical;
    this.satellites = Math.max(1, satellites);
    this.edges = edges.flatMap((e) => {
      const c = this.curve(e.from, e.to);
      return c ? [{ ...e, ...c }] : [];
    });
  }

  setFocus(focus: { nodes: Set<string>; edges: Set<string> } | null) {
    this.focus = focus;
  }

  /** Sends a pulse along a chain of nodes, e.g. person → entry → core. */
  send(path: string[], color: string, opts: { size?: number; onArrive?: (nodeId: string, last: boolean) => void } = {}) {
    const curves: Curve[] = [];
    for (let i = 0; i < path.length - 1; i++) {
      const c = this.curve(path[i], path[i + 1]);
      if (!c) return;
      curves.push(c);
    }
    if (curves.length) this.particles.push({ path, seg: 0, t: 0, curves, color, size: opts.size ?? 1, onArrive: opts.onArrive });
  }

  ripple(nodeId: string, color: string, strength = 1) {
    if (!this.nodes.has(nodeId)) return;
    this.ripples.push({ node: nodeId, born: performance.now(), color, strength });
    this.heat.set(nodeId, Math.min(1.4, (this.heat.get(nodeId) ?? 0) + 0.6 * strength));
  }

  float(nodeId: string, text: string, color: string) {
    const used = new Set(this.floats.filter((f) => f.node === nodeId).map((f) => f.slot));
    let slot = 0;
    while (used.has(slot)) slot++;
    this.floats.push({ node: nodeId, text, color, born: performance.now(), slot });
  }

  pulseCore(amount: number) {
    this.coreEnergy = Math.min(1.4, this.coreEnergy + amount);
  }

  // ---- geometry

  /** A smooth S-curve between two nodes, leaving and entering along the flow direction. Links and pulses share it. */
  private curve(fromId: string, toId: string): Curve | null {
    const a = this.nodes.get(fromId);
    const b = this.nodes.get(toId);
    if (!a || !b) return null;
    const p0 = { x: a.x, y: a.y };
    const p1 = { x: b.x, y: b.y };
    const k = 0.5;
    const c1 = this.vertical ? { x: p0.x, y: p0.y + (p1.y - p0.y) * k } : { x: p0.x + (p1.x - p0.x) * k, y: p0.y };
    const c2 = this.vertical ? { x: p1.x, y: p1.y - (p1.y - p0.y) * k } : { x: p1.x - (p1.x - p0.x) * k, y: p1.y };
    let len = 0;
    let prev = p0;
    for (let i = 1; i <= 16; i++) {
      const p = bez({ p0, c1, c2, p1, len: 0 }, i / 16);
      len += Math.hypot(p.x - prev.x, p.y - prev.y);
      prev = p;
    }
    return { p0, c1, c2, p1, len };
  }

  // ---- simulation

  private step(dt: number) {
    const now = performance.now();
    const speed = Math.max(240, Math.min(this.w, this.h) * 0.6);
    for (const p of this.particles) {
      const c = p.curves[p.seg];
      p.t += (speed * dt) / Math.max(40, c.len);
      if (p.t < 1) continue;
      const last = p.seg === p.curves.length - 1;
      p.onArrive?.(p.path[p.seg + 1], last);
      if (last) p.t = 2;
      else {
        p.seg++;
        p.t = 0;
      }
    }
    this.particles = this.particles.filter((p) => p.t <= 1);
    this.ripples = this.ripples.filter((r) => now - r.born < RIPPLE_MS);
    this.floats = this.floats.filter((f) => now - f.born < FLOAT_MS);
    this.coreEnergy *= Math.pow(0.3, dt);
    for (const [k, v] of this.heat) {
      const nv = v * Math.pow(0.35, dt);
      if (nv < 0.01) this.heat.delete(k);
      else this.heat.set(k, nv);
    }
  }

  // ---- drawing

  private draw(now: number) {
    const { ctx } = this;
    const time = now / 1000;
    ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    ctx.clearRect(0, 0, this.w, this.h);
    this.drawPaper();
    this.drawCoreHalo(time);
    for (const e of this.edges) this.drawEdge(e, time);
    for (const [id, v] of this.heat) this.drawHeat(id, v);
    for (const r of this.ripples) this.drawRipple(r, now);
    for (const p of this.particles) this.drawParticle(p);

    this.top.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    this.top.clearRect(0, 0, this.w, this.h);
    for (const f of this.floats) this.drawFloat(f, now);
  }

  /** Dotted paper, fading towards the edges; rendered once per size/theme. */
  private drawPaper() {
    if (!this.paper) {
      const c = document.createElement("canvas");
      c.width = this.canvas.width;
      c.height = this.canvas.height;
      const g = c.getContext("2d")!;
      g.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
      g.fillStyle = this.theme.lineStrong;
      const cx = this.w / 2;
      const cy = this.h / 2;
      const R = Math.hypot(cx, cy);
      for (let x = GRID / 2; x < this.w; x += GRID) {
        for (let y = GRID / 2; y < this.h; y += GRID) {
          g.globalAlpha = 0.85 - 0.6 * (Math.hypot(x - cx, y - cy) / R);
          g.fillRect(x - 0.75, y - 0.75, 1.5, 1.5);
        }
      }
      this.paper = c;
    }
    this.ctx.drawImage(this.paper, 0, 0, this.w, this.h);
  }

  private faded(key: string) {
    return this.focus && !this.focus.edges.has(key) ? 0.25 : 1;
  }

  private drawEdge(e: GEdge & Curve, time: number) {
    const { ctx, theme } = this;
    const key = `${e.from}>${e.to}`;
    const lit = !!this.focus?.edges.has(key);
    const f = this.faded(key);
    ctx.beginPath();
    ctx.moveTo(e.p0.x, e.p0.y);
    ctx.bezierCurveTo(e.c1.x, e.c1.y, e.c2.x, e.c2.y, e.p1.x, e.p1.y);
    ctx.lineCap = "round";

    if (e.ghost) {
      ctx.setLineDash([2, 6]);
      ctx.strokeStyle = rgba(theme.faint, 0.55 * f);
      ctx.lineWidth = 1;
      ctx.stroke();
      ctx.setLineDash([]);
      return;
    }
    ctx.strokeStyle = lit ? rgba(theme.accent, 0.55) : rgba(theme.dark ? theme.faint : theme.lineStrong, (0.55 + 0.45 * e.weight) * f);
    ctx.lineWidth = 1 + 2.2 * e.weight;
    ctx.stroke();

    // A slow procession of dots on busy links: it reads as "connected" even when nothing is happening.
    if (e.weight > 0.12) {
      ctx.setLineDash([0.1, 18]);
      ctx.lineDashOffset = -time * (14 + 22 * e.weight);
      ctx.strokeStyle = rgba(lit ? theme.accent : theme.faint, (lit ? 0.9 : 0.7) * f);
      ctx.lineWidth = 2.6;
      ctx.stroke();
      ctx.setLineDash([]);
    }
  }

  private drawCoreHalo(time: number) {
    const n = this.nodes.get("core");
    if (!n) return;
    const { ctx, theme } = this;
    const e = this.coreEnergy;
    const dim = this.focus && !this.focus.nodes.has("core") ? 0.5 : 1;

    const R = n.r * (3.2 + e * 0.6);
    const g = ctx.createRadialGradient(n.x, n.y, n.r * 0.8, n.x, n.y, R);
    g.addColorStop(0, rgba(theme.accent, (theme.dark ? 0.22 : 0.14) * (1 + e) * dim));
    g.addColorStop(1, rgba(theme.accent, 0));
    ctx.fillStyle = g;
    ctx.beginPath();
    ctx.arc(n.x, n.y, R, 0, Math.PI * 2);
    ctx.fill();

    // Orbits: thin rings turning at different speeds, one satellite per agent on the middle ring.
    const rings = [
      { r: 1.55, dash: [3, 5], speed: 0.12 },
      { r: 2.05, dash: [n.r * 0.9, n.r * 0.3], speed: -0.07 },
      { r: 2.6, dash: [1, 7], speed: 0.04 },
    ];
    for (const ring of rings) {
      ctx.save();
      ctx.translate(n.x, n.y);
      ctx.rotate(time * ring.speed);
      ctx.beginPath();
      ctx.arc(0, 0, n.r * ring.r, 0, Math.PI * 2);
      ctx.setLineDash(ring.dash);
      ctx.strokeStyle = rgba(theme.dark ? theme.faint : theme.lineStrong, (0.9 + e * 0.4) * dim);
      ctx.lineWidth = 1;
      ctx.stroke();
      ctx.restore();
    }
    ctx.setLineDash([]);
    for (let i = 0; i < this.satellites; i++) {
      const ang = time * 0.3 + (i / this.satellites) * Math.PI * 2;
      const x = n.x + Math.cos(ang) * n.r * 2.05;
      const y = n.y + Math.sin(ang) * n.r * 2.05;
      ctx.fillStyle = rgba(theme.panel, dim);
      ctx.beginPath();
      ctx.arc(x, y, 5, 0, Math.PI * 2);
      ctx.fill();
      ctx.fillStyle = rgba(theme.accent, dim);
      ctx.beginPath();
      ctx.arc(x, y, 3, 0, Math.PI * 2);
      ctx.fill();
    }
  }

  private drawHeat(id: string, v: number) {
    const n = this.nodes.get(id);
    if (!n || n.kind === "core") return;
    const { ctx, theme } = this;
    const R = n.r + 26 * Math.min(1, v);
    const g = ctx.createRadialGradient(n.x, n.y, n.r * 0.5, n.x, n.y, R);
    g.addColorStop(0, rgba(theme.accent, 0.16 * Math.min(1, v)));
    g.addColorStop(1, rgba(theme.accent, 0));
    ctx.fillStyle = g;
    ctx.beginPath();
    ctx.arc(n.x, n.y, R, 0, Math.PI * 2);
    ctx.fill();
  }

  private drawRipple(r: Ripple, now: number) {
    const n = this.nodes.get(r.node);
    if (!n) return;
    const { ctx } = this;
    const k = (now - r.born) / RIPPLE_MS;
    const d = (1 - Math.pow(1 - k, 3)) * (8 + 10 * r.strength);
    ctx.beginPath();
    if (n.hw && n.hh) ctx.roundRect(n.x - n.hw - d, n.y - n.hh - d, 2 * (n.hw + d), 2 * (n.hh + d), Math.min(n.hh, 16) + d);
    else ctx.arc(n.x, n.y, n.r + d, 0, Math.PI * 2);
    ctx.strokeStyle = rgba(r.color, (1 - k) * (1 - k) * 0.5);
    ctx.lineWidth = 1.25;
    ctx.stroke();
  }

  private drawParticle(p: Particle) {
    const { ctx } = this;
    const c = p.curves[p.seg];
    const head = bez(c, p.t);
    const tailPx = 56 * p.size;
    const steps = 12;
    for (let i = steps; i >= 1; i--) {
      const tt = p.t - (tailPx / Math.max(40, c.len)) * (i / steps);
      if (tt < 0) continue;
      const q = bez(c, tt);
      const k = 1 - i / steps;
      ctx.fillStyle = rgba(p.color, 0.35 * k * k);
      ctx.beginPath();
      ctx.arc(q.x, q.y, (0.8 + 2 * k) * p.size, 0, Math.PI * 2);
      ctx.fill();
    }
    const g = ctx.createRadialGradient(head.x, head.y, 0, head.x, head.y, 10 * p.size);
    g.addColorStop(0, rgba(p.color, 0.35));
    g.addColorStop(1, rgba(p.color, 0));
    ctx.fillStyle = g;
    ctx.beginPath();
    ctx.arc(head.x, head.y, 10 * p.size, 0, Math.PI * 2);
    ctx.fill();
    ctx.fillStyle = this.theme.panel;
    ctx.beginPath();
    ctx.arc(head.x, head.y, 4.2 * p.size, 0, Math.PI * 2);
    ctx.fill();
    ctx.fillStyle = p.color;
    ctx.beginPath();
    ctx.arc(head.x, head.y, 3 * p.size, 0, Math.PI * 2);
    ctx.fill();
  }

  /** A small card like the app's tooltips: who did what, beside the resource it happened at. */
  private drawFloat(f: Float, now: number) {
    const n = this.nodes.get(f.node);
    if (!n) return;
    const ctx = this.top;
    const { theme } = this;
    const k = (now - f.born) / FLOAT_MS;
    const alpha = k < 0.1 ? k / 0.1 : k > 0.72 ? (1 - k) / 0.28 : 1;
    ctx.font = '500 12.5px "Inter", "PingFang SC", "Microsoft YaHei", sans-serif';
    const tw = ctx.measureText(f.text).width;
    const bw = tw + 30;
    const bh = 28;
    // Resources sit in the right-hand column: the label goes on the link side. Elsewhere above the node.
    const beside = n.kind === "resource" && !this.vertical;
    let x = beside ? n.x - (n.hw ?? n.r) - 16 - bw : n.x - bw / 2;
    x = Math.max(8, Math.min(this.w - bw - 8, x));
    const y = (beside ? n.y - bh / 2 : n.y - (n.hh ?? n.r) - 14 - bh) - f.slot * 34 - k * 8;

    ctx.globalAlpha = Math.max(0, alpha);
    ctx.shadowColor = theme.dark ? "rgba(0,0,0,0.5)" : "rgba(28,27,25,0.12)";
    ctx.shadowBlur = 14;
    ctx.shadowOffsetY = 4;
    ctx.fillStyle = theme.panel;
    ctx.beginPath();
    ctx.roundRect(x, y, bw, bh, 9);
    ctx.fill();
    ctx.shadowColor = "transparent";
    ctx.strokeStyle = theme.line;
    ctx.lineWidth = 1;
    ctx.stroke();
    ctx.fillStyle = f.color;
    ctx.beginPath();
    ctx.arc(x + 13, y + bh / 2, 3, 0, Math.PI * 2);
    ctx.fill();
    ctx.fillStyle = theme.fg;
    ctx.textBaseline = "middle";
    ctx.fillText(f.text, x + 22, y + bh / 2 + 0.5);
    ctx.globalAlpha = 1;
  }
}

function bez(c: Curve, t: number): Pt {
  const u = 1 - t;
  return {
    x: u * u * u * c.p0.x + 3 * u * u * t * c.c1.x + 3 * u * t * t * c.c2.x + t * t * t * c.p1.x,
    y: u * u * u * c.p0.y + 3 * u * u * t * c.c1.y + 3 * u * t * t * c.c2.y + t * t * t * c.p1.y,
  };
}
