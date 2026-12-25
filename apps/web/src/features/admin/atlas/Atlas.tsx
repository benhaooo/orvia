import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { PaneHeader } from "@/layout/PaneHeader";
import { useMedia } from "@/lib/media";
import { IconButton, Loading, Segmented, cx } from "@/ui";
import { ArrowLeft, Expand, Shrink, X } from "@/ui/icons";

import { useAtlas } from "../api";
import { Detail, type Call } from "./Detail";
import { Director } from "./director";
import type { Engine } from "./engine";
import { focusOf, layout } from "./layout";
import { NodeView } from "./NodeView";
import { Feed, Legend, Stats } from "./Panels";
import { ReplayBar } from "./ReplayBar";
import { useTheme } from "./theme";
import type { AtlasData, Mode, Tick } from "./types";
import { useDemo, useLive, useReplay } from "./useFeeds";

const RANGES = [
  { value: 1, label: "24 小时" },
  { value: 7, label: "7 天" },
  { value: 30, label: "30 天" },
];
const MODES: { value: Mode; label: string }[] = [
  { value: "live", label: "实时" },
  { value: "replay", label: "回放" },
  { value: "demo", label: "演示" },
];
const DEMO_PEOPLE = [
  "市场部 · 林",
  "销售部 · 周",
  "财务部 · 陈",
  "人事部 · 王",
  "产品部 · 赵",
  "运营部 · 吴",
  "总经办 · 孙",
];

export function Atlas() {
  const theme = useTheme();
  const wide = useMedia("(min-width: 1280px)");
  const [days, setDays] = useState(7);
  const atlas = useAtlas(days);
  const data: AtlasData | null = atlas.data ?? null;
  const error = atlas.error?.message ?? null;
  const [mode, setMode] = useState<Mode>("live");
  // 实时模式下新收到的请求，叠加在已加载的统计上；重新加载数据后清零。
  const [live, setLive] = useState({ data, runs: 0, toolCalls: 0, calls: [] as Call[] });
  if (live.data !== data) setLive({ data, runs: 0, toolCalls: 0, calls: [] });
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [hover, setHover] = useState<string | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [ticks, setTicks] = useState<Tick[]>([]);
  const [fullscreen, setFullscreen] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  const pageRef = useRef<HTMLDivElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const overlayRef = useRef<HTMLCanvasElement>(null);
  const engineRef = useRef<Engine | null>(null);
  const [director] = useState(
    () =>
      new Director(theme, (t) =>
        setTicks((xs) => [{ ...t, key: Math.random() }, ...xs].slice(0, 30)),
      ),
  );

  useLayoutEffect(() => {
    const stage = stageRef.current!;
    const engine = director.mount(canvasRef.current!, overlayRef.current!);
    engineRef.current = engine;
    const ro = new ResizeObserver(() => {
      const r = stage.getBoundingClientRect();
      engine.resize(r.width, r.height);
      setSize({ w: r.width, h: r.height });
    });
    ro.observe(stage);
    engine.start();
    const onFs = () => setFullscreen(document.fullscreenElement === pageRef.current);
    document.addEventListener("fullscreenchange", onFs);
    const clock = setInterval(() => setNow(Date.now()), 5000);
    return () => {
      ro.disconnect();
      engine.stop();
      document.removeEventListener("fullscreenchange", onFs);
      clearInterval(clock);
    };
  }, [director]);

  useEffect(() => director.setTheme(theme), [theme, director]);

  const demoPeople = useMemo(
    () =>
      mode === "demo" && data && data.people.length < 3
        ? DEMO_PEOPLE.map((name, i) => ({ id: `demo-${i}`, name, avatarUrl: null, runs: 0 }))
        : null,
    [mode, data],
  );
  const graph = useMemo(
    () =>
      data && size.w > 0 ? layout(data, size.w, size.h, { demoPeople, statsOnStage: !wide }) : null,
    [data, size, demoPeople, wide],
  );

  useEffect(() => {
    director.update(data, graph);
    if (graph)
      engineRef.current?.setGraph(
        graph.nodes,
        graph.edges,
        graph.vertical,
        data?.agents.length ?? 1,
      );
  }, [director, graph, data]);

  const focusId = hover ?? selected;
  const focus = useMemo(
    () => (graph && focusId ? focusOf(graph, focusId) : null),
    [graph, focusId],
  );
  useEffect(() => engineRef.current?.setFocus(focus), [focus]);

  const stream = useLive(director, mode, (a) => {
    if (a.type === "run") setLive((x) => ({ ...x, runs: x.runs + 1 }));
    if (a.type === "tool") {
      const call = {
        key: `${a.runId}:${a.at}:${a.tool}`,
        at: a.at,
        userId: a.userId,
        tool: a.tool,
        label: a.label,
        ok: a.ok,
      };
      setLive((x) => ({ ...x, toolCalls: x.toolCalls + 1, calls: [...x.calls, call] }));
    }
  });
  const replay = useReplay(director, data, mode === "replay");
  useDemo(director, graph, data, mode === "demo");

  function switchMode(m: Mode) {
    director.clear();
    setTicks([]);
    setMode(m);
  }

  const calls: Call[] = useMemo(() => {
    if (!data) return [];
    const runUser = new Map(data.replay.runs.map((r) => [r.id, r.userId]));
    return [
      ...data.replay.tools.map((t) => ({
        key: `${t.runId}:${t.at}:${t.tool}`,
        at: t.at,
        userId: runUser.get(t.runId) ?? null,
        tool: t.tool,
        label: t.label,
        ok: t.ok,
      })),
      ...live.calls,
    ];
  }, [data, live.calls]);

  const range = RANGES.find((r) => r.value === days)!.label;
  const connectedCount = data?.resources.filter((r) => r.connected).length ?? 0;
  const stats = data
    ? [
        { label: `对话 · ${range}`, value: data.totals.runs + live.runs },
        { label: "资源调用", value: data.totals.toolCalls + live.toolCalls },
        { label: "使用人数", value: data.totals.users, suffix: ` / ${data.totals.members}` },
        { label: "已接入资源", value: connectedCount },
      ]
    : [];
  const sel = selected ? graph?.byId.get(selected) : undefined;
  const idle = mode === "live" && now - stream.lastAt > 20_000 && !replay.empty;
  const detail = sel && data && <Detail node={sel} data={data} calls={calls} range={range} />;

  return (
    <>
      <PaneHeader
        title="全景"
        meta={<ModeBadge mode={mode} connected={stream.connected} />}
        actions={
          <>
            <Segmented value={mode} options={MODES} onChange={switchMode} />
            <Segmented value={days} options={RANGES} onChange={setDays} className="max-sm:hidden" />
            <IconButton
              label={fullscreen ? "退出全屏" : "全屏展示"}
              onClick={() =>
                document.fullscreenElement
                  ? document.exitFullscreen()
                  : pageRef.current?.requestFullscreen()
              }
            >
              {fullscreen ? <Shrink className="h-4 w-4" /> : <Expand className="h-4 w-4" />}
            </IconButton>
          </>
        }
      />
      <div ref={pageRef} className="flex min-h-0 flex-1 bg-panel">
        <div
          ref={stageRef}
          role="presentation"
          className="relative min-h-[560px] min-w-0 flex-1 overflow-hidden select-none"
          onClick={(e) => e.target === e.currentTarget && setSelected(null)}
          onKeyDown={(e) => e.key === "Escape" && setSelected(null)}
        >
          <canvas ref={canvasRef} className="pointer-events-none absolute inset-0" />
          {graph?.headers.map((h) => (
            <span
              key={h.label}
              className="pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 text-[12px] font-medium tracking-[0.12em] text-faint"
              style={{ left: h.x, top: h.y }}
            >
              {h.label}
            </span>
          ))}
          {graph?.nodes.map((n) => (
            <NodeView
              key={n.id}
              n={n}
              dim={!!focus && !focus.nodes.has(n.id)}
              selected={selected === n.id}
              onHover={(on) => setHover(on ? n.id : null)}
              onClick={() => setSelected(selected === n.id ? null : n.id)}
            />
          ))}
          <canvas ref={overlayRef} className="pointer-events-none absolute inset-0" />

          {!data && (
            <div className="absolute inset-0 grid place-items-center">
              {error ? <p className="text-sm text-bad">{error}</p> : <Loading />}
            </div>
          )}
          {!wide && data && (
            <div className="pointer-events-none absolute inset-x-0 top-0 p-4">
              <Stats items={stats} strip />
            </div>
          )}

          <div className="pointer-events-none absolute inset-x-0 bottom-0 flex items-end justify-between gap-3 p-4 md:p-5">
            <div className="pointer-events-auto">{!wide && <Legend theme={theme} />}</div>
            <div className="pointer-events-auto absolute bottom-4 left-1/2 -translate-x-1/2 md:bottom-5">
              {mode === "replay" ? (
                <ReplayBar
                  playing={replay.playing}
                  progress={replay.progress}
                  at={replay.at}
                  speed={replay.speed}
                  empty={replay.empty}
                  onToggle={() => replay.setPlaying(!replay.playing)}
                  onSpeed={() => replay.setSpeed(replay.speed === 4 ? 1 : replay.speed * 2)}
                />
              ) : idle ? (
                <button
                  onClick={() => switchMode("replay")}
                  className="rounded-full border border-line bg-panel px-4 py-2 text-[13px] whitespace-nowrap text-muted shadow-soft hover:text-fg"
                >
                  暂时没有新的请求 · 回放最近 {range} →
                </button>
              ) : null}
            </div>
          </div>

          {!wide && detail && (
            <div className="slide-in-right absolute top-3 right-3 bottom-3 z-10 flex w-[min(340px,calc(100%-24px))] flex-col overflow-hidden rounded-2xl border border-line bg-panel shadow-float">
              <div className="flex justify-end p-2">
                <IconButton label="关闭" onClick={() => setSelected(null)}>
                  <X className="h-4 w-4" />
                </IconButton>
              </div>
              <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-5">{detail}</div>
            </div>
          )}
        </div>

        {wide && (
          <aside className="flex w-[340px] shrink-0 flex-col border-l border-line bg-bg">
            {detail ? (
              <>
                <div className="flex h-12 shrink-0 items-center px-3">
                  <button
                    onClick={() => setSelected(null)}
                    className="flex items-center gap-1.5 rounded-lg px-2 py-1 text-[13px] text-muted hover:bg-hover hover:text-fg"
                  >
                    <ArrowLeft className="h-3.5 w-3.5" /> 概况
                  </button>
                </div>
                <div key={selected} className="fade-up min-h-0 flex-1 overflow-y-auto px-5 pb-6">
                  {detail}
                </div>
              </>
            ) : (
              <>
                <div className="shrink-0 space-y-4 px-5 pt-5 pb-4">
                  <p className="text-[13.5px] leading-relaxed text-muted">
                    {data
                      ? `一个智能体，连接 ${connectedCount} 类企业资源，服务 ${data.totals.members} 位成员。点任意节点查看详情。`
                      : " "}
                  </p>
                  {data && <Stats items={stats} />}
                  <Legend theme={theme} />
                </div>
                <div className={cx("flex min-h-0 flex-1 flex-col border-t border-line")}>
                  <div className="px-5 pt-4 pb-1 text-[12px] font-medium tracking-[0.08em] text-faint">
                    {mode === "replay" ? "回放动态" : mode === "demo" ? "演示动态" : "实时动态"}
                  </div>
                  <div className="min-h-0 flex-1 overflow-y-auto px-3 pb-4">
                    <Feed ticks={ticks} theme={theme} replay={mode === "replay"} />
                  </div>
                </div>
              </>
            )}
          </aside>
        )}
      </div>
    </>
  );
}

function ModeBadge({ mode, connected }: { mode: Mode; connected: boolean }) {
  const [text, dot] =
    mode === "live"
      ? [connected ? "实时" : "连接中", connected ? "bg-ok" : "bg-warn"]
      : mode === "replay"
        ? ["回放", "bg-accent"]
        : ["演示 · 模拟数据", "bg-warn"];
  return (
    <span className="flex items-center gap-1.5 rounded-md bg-sunken px-1.5 py-0.5 text-[12px] font-medium text-muted">
      <span className="relative flex h-1.5 w-1.5">
        {mode === "live" && connected && (
          <span
            className={cx(
              "absolute inline-flex h-full w-full animate-ping rounded-full opacity-60",
              dot,
            )}
          />
        )}
        <span className={cx("relative inline-flex h-1.5 w-1.5 rounded-full", dot)} />
      </span>
      {text}
    </span>
  );
}
