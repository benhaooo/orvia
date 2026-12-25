import { useEffect, useEffectEvent, useMemo, useRef, useState } from "react";

import { reconnectDelay } from "@/lib/retry";

import type { Director } from "./director";
import type { Layout } from "./layout";
import { buildTimeline } from "./timeline";
import type { Act, AtlasData, Mode } from "./types";

export function useLive(
  director: Director,
  mode: Mode,
  onCount: (a: Act & { at: string }) => void,
) {
  const [connected, setConnected] = useState(false);
  const [lastAt, setLastAt] = useState(() => Date.now());
  const onAct = useEffectEvent((a: Act & { at: string }) => {
    setLastAt(Date.now());
    onCount(a);
    if (mode === "live") director.play(a, new Date(a.at));
  });

  useEffect(() => {
    let es: EventSource;
    let timer: number | undefined;
    const connect = () => {
      es = new EventSource("/api/admin/atlas/stream");
      es.addEventListener("ready", () => setConnected(true));
      es.addEventListener("error", () => {
        setConnected(false);
        if (es.readyState === EventSource.CLOSED)
          timer = window.setTimeout(connect, reconnectDelay());
      });
      es.addEventListener("message", (m: MessageEvent<string>) =>
        onAct(JSON.parse(m.data) as Act & { at: string }),
      );
    };
    connect();
    return () => {
      clearTimeout(timer);
      es.close();
    };
  }, []);

  return { connected, lastAt };
}

export function useReplay(director: Director, data: AtlasData | null, active: boolean) {
  const [playing, setPlaying] = useState(true);
  const [speed, setSpeed] = useState(1);
  const [state, setState] = useState<{ at: Date | null; progress: number }>({
    at: null,
    progress: 0,
  });
  const timeline = useMemo(() => (data ? buildTimeline(data) : []), [data]);
  // 换了数据或重新进入回放时从头播放。
  const [start, setStart] = useState({ timeline, active });
  if (start.timeline !== timeline || start.active !== active) {
    setStart({ timeline, active });
    setState({ at: null, progress: 0 });
  }
  const cursor = useRef<{ timeline: typeof timeline; i: number; t: number } | null>(null);

  useEffect(() => {
    if (!active) {
      cursor.current = null;
      return;
    }
    const tl = timeline;
    if (!playing || tl.length === 0) return;
    const total = tl.at(-1)!.t + 2500;
    const id = setInterval(() => {
      if (cursor.current?.timeline !== tl) cursor.current = { timeline: tl, i: 0, t: 0 };
      const c = cursor.current;
      c.t += 50 * speed;
      let at: Date | null = null;
      while (c.i < tl.length && tl[c.i].t <= c.t) {
        const ev = tl[c.i++];
        director.play(ev.act, ev.real);
        at = ev.real;
      }
      if (c.t >= total) {
        cursor.current = null;
        director.clear();
      }
      setState((s) => ({ at: at ?? s.at, progress: Math.min(1, c.t / total) }));
    }, 50);
    return () => clearInterval(id);
  }, [active, playing, speed, director, timeline]);

  return {
    ...state,
    playing,
    setPlaying,
    speed,
    setSpeed,
    empty: !data || data.replay.runs.length === 0,
  };
}

const pick = <T>(xs: T[]): T => xs[Math.floor(Math.random() * xs.length)];

export function useDemo(
  director: Director,
  graph: Layout | null,
  data: AtlasData | null,
  active: boolean,
) {
  useEffect(() => {
    if (!active || !graph || !data) return;
    const people = graph.nodes.filter((n) => n.kind === "person" && n.id !== "p:others");
    const tools = data.resources
      .filter((r) => r.connected)
      .flatMap((r) => r.tools.filter((t) => t.enabled));
    const entries = data.entries.map((e) => e.id).filter((e) => e !== "scheduled");
    if (people.length === 0 || tools.length === 0) return;
    let n = 0;
    let timer = 0;
    const next = () => {
      const p = pick(people);
      const runId = `demo-${n++}`;
      const userId = p.id.slice(2);
      director.play(
        {
          type: "run",
          runId,
          userId,
          userName: p.label,
          entry: Math.random() < 0.12 ? "scheduled" : pick(entries),
        },
        new Date(),
      );
      for (let i = 0, k = 1 + Math.floor(Math.random() * 3); i < k; i++) {
        const { name, label } = pick(tools);
        director.play(
          { type: "tool", runId, userId, tool: name, label, ok: Math.random() > 0.04 },
          new Date(),
        );
      }
      director.play({ type: "done", runId, userId, status: "succeeded" }, new Date());
      timer = window.setTimeout(next, 900 + Math.random() * 1700);
    };
    next();
    return () => clearTimeout(timer);
  }, [active, graph, data, director]);
}
