import { fmtTime } from "@/lib/format";
import { Tooltip } from "@/ui";
import { Pause, Play } from "@/ui/icons";

/** Floating transport for replay: play/pause, progress, the replayed moment, speed. */
export function ReplayBar({
  playing,
  progress,
  at,
  speed,
  empty,
  onToggle,
  onSpeed,
}: {
  playing: boolean;
  progress: number;
  at: Date | null;
  speed: number;
  empty: boolean;
  onToggle: () => void;
  onSpeed: () => void;
}) {
  return (
    <div className="flex w-[360px] max-w-[calc(100vw-48px)] items-center gap-3 rounded-full border border-line bg-panel py-1.5 pr-2 pl-1.5 shadow-float">
      <Tooltip content={playing ? "暂停" : "播放"} side="top">
        <button
          onClick={onToggle}
          className="grid h-8 w-8 shrink-0 place-items-center rounded-full bg-fg text-panel hover:bg-fg/85"
          aria-label={playing ? "暂停" : "播放"}
        >
          {playing ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
        </button>
      </Tooltip>
      <div className="h-1 flex-1 overflow-hidden rounded-full bg-sunken">
        <div className="h-full rounded-full bg-fg/70" style={{ width: `${progress * 100}%` }} />
      </div>
      <span className="w-[84px] shrink-0 text-right text-[12.5px] text-muted tabular-nums">{empty ? "没有记录" : at ? fmtTime(at) : "开始回放"}</span>
      <button onClick={onSpeed} className="h-7 w-10 shrink-0 rounded-full bg-sunken text-[12px] font-medium tabular-nums hover:bg-hover">
        {speed}×
      </button>
    </div>
  );
}
