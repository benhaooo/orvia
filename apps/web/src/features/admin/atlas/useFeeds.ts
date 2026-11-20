import { useEffect, useRef, useState } from "react";
import type { Director } from "./director";
import type { Layout } from "./layout";
import { buildTimeline } from "./timeline";
import type { Act, AtlasData, Mode } from "./types";

/** Live activity of the tenant over SSE. Counts always; plays only in live mode. */
export function useLive(director: Director, mode: Mode, onCount: (a: Act & { at: string }) => void) {
  const [connected, setConnected] = useState(false);
  const [lastAt, setLastAt] = useState(() => Date.now());
  const modeRef = useRef(mode);
  modeRef.current = mode;
  const countRef = useRef(onCount);
  countRef.current = onCount;

  useEffect(() => {
    const es = new EventSource("/api/admin/atlas/stream");
    es.addEventListener("ready", () => setConnected(true));
    es.onerror = () => setConnected(false);
    es.onmessage = (m) => {
      const a = JSON.parse(m.data) as Act & { at: string };
      setLastAt(Date.now());
      countRef.current(a);
      if (modeRef.current === "live") director.play(a, new Date(a.at));
    };
    return () => es.close();
  }, [director]);

  return { connected, lastAt };
}

/** Replays the period's real activity, quiet gaps squeezed; loops. */
export function useReplay(director: Director, data: AtlasData | null, active: boolean) {
  const [playing, setPlaying] = useState(true);
  const [speed, setSpeed] = useState(1);
  const [state, setState] = useState<{ at: Date | null; progress: number }>({ at: null, progress: 0 });
  const timeline = useRef<ReturnType<typeof buildTimeline>>([]);
  const cursor = useRef({ i: 0, t: 0 });

  useEffect(() => {
    timeline.current = data ? buildTimeline(data) : [];
    cursor.current = { i: 0, t: 0 };
    setState({ at: null, progress: 0 });
  }, [data, active]);

  useEffect(() => {
    const tl = timeline.current;
    if (!active || !playing || tl.length === 0) return;
    const total = tl.at(-1)!.t + 2500;
    const id = setInterval(() => {
      const c = cursor.current;
      c.t += 50 * speed;
      let at: Date | null = null;
      while (c.i < tl.length && tl[c.i].t <= c.t) {
        const ev = tl[c.i++];
        director.play(ev.act, ev.real);
        at = ev.real;
      }
      if (c.t >= total) {
        cursor.current = { i: 0, t: 0 };
        director.clear();
      }
      setState((s) => ({ at: at ?? s.at, progress: Math.min(1, c.t / total) }));
    }, 50);
    return () => clearInterval(id);
  }, [active, playing, speed, director, data]);

  return { ...state, playing, setPlaying, speed, setSpeed, empty: !data || data.replay.runs.length === 0 };
}

const pick = <T,>(xs: T[]): T => xs[Math.floor(Math.random() * xs.length)];
const wait = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** Simulated traffic over the real topology, for presenting a system that is still quiet. */
export function useDemo(director: Director, graph: Layout | null, data: AtlasData | null, active: boolean) {
  useEffect(() => {
    if (!active || !graph || !data) return;
    const people = graph.nodes.filter((n) => n.kind === "person" && n.id !== "p:others");
    const tools = data.resources.filter((r) => r.connected).flatMap((r) => r.toolStats.filter((t) => t.enabled).map((t) => t.name));
    const entries = data.entries.map((e) => e.id).filter((e) => e !== "scheduled");
    if (people.length === 0 || tools.length === 0) return;
    let stop = false;
    let n = 0;
    void (async () => {
      while (!stop) {
        const p = pick(people);
        const runId = `demo-${n++}`;
        const userId = p.id.slice(2);
        director.play({ type: "run", runId, userId, userName: p.label, entry: Math.random() < 0.12 ? "scheduled" : pick(entries) }, new Date());
        for (let i = 0, k = 1 + Math.floor(Math.random() * 3); i < k; i++) director.play({ type: "tool", runId, userId, tool: pick(tools), ok: Math.random() > 0.04 }, new Date());
        director.play({ type: "done", runId, userId, status: "succeeded" }, new Date());
        await wait(900 + Math.random() * 1700);
      }
    })();
    return () => {
      stop = true;
    };
  }, [active, graph, data, director]);
}
