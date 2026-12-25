import { useState } from "react";

import { linkClick } from "@/app/router";
import { PaneHeader } from "@/layout/PaneHeader";
import { fmtWhen } from "@/lib/format";
import {
  Badge,
  Button,
  Card,
  Empty,
  IconButton,
  Loading,
  Switch,
  confirmDialog,
  cx,
  toast,
} from "@/ui";
import { Clock, Trash } from "@/ui/icons";

import { useMyTasks, useTaskAction, type TaskAction } from "./api";
import { resultText, runNote, type RunNote } from "./format";
import type { ScheduledTask } from "./types";

const EXAMPLE =
  "每个工作日早上 9 点，把 test 群前一天的讨论总结一下发给我：讨论了什么、定了什么、谁负责什么";

const NOTE_COLOR: Record<RunNote["tone"], string> = {
  accent: "text-accent",
  neutral: "text-muted",
  warn: "text-warn",
  bad: "text-bad",
};

function Note({ note }: { note: RunNote | null }) {
  if (!note) return null;
  return (
    <span className={cx("ml-1", NOTE_COLOR[note.tone])}>
      {note.label}
      {note.detail && `：${note.detail}`}
    </span>
  );
}

export function TasksPage({ onTry }: { onTry: (text: string) => Promise<void> }) {
  const { data: tasks } = useMyTasks();
  const action = useTaskAction();
  const [busy, setBusy] = useState<string | null>(null);
  const [trying, setTrying] = useState(false);

  async function tryExample() {
    setTrying(true);
    try {
      await onTry(EXAMPLE);
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setTrying(false);
    }
  }

  async function act(t: ScheduledTask, what: TaskAction) {
    if (
      what === "delete" &&
      !(await confirmDialog({
        title: `删除定时任务「${t.name}」？`,
        body: "删除后不再运行，已有的运行记录保留。",
        confirmLabel: "删除",
        danger: true,
      }))
    )
      return;
    setBusy(t.id + what);
    try {
      await action.mutateAsync({ task: t, action: what });
      if (what === "run") toast(`「${t.name}」已开始运行，结果${resultText(t)}`);
      if (what === "toggle") toast(t.enabled ? `已暂停「${t.name}」` : `已恢复「${t.name}」`);
    } catch (e) {
      toast((e as Error).message, "error");
    } finally {
      setBusy(null);
    }
  }

  return (
    <>
      <PaneHeader title="我的定时任务" meta={tasks && <Badge>{tasks.length}</Badge>} />
      <div className="page-scroll min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[760px] px-5 py-8 md:px-8">
          <div className="rounded-2xl bg-sunken px-5 py-4">
            <div className="text-[15px] font-medium">在对话里告诉助手就能创建</div>
            <p className="mt-1 text-[14px] leading-relaxed text-muted">
              说清楚什么时候、做什么、结果要不要发到飞书。创建前会让你确认，之后按时以你的权限运行，每次的结果都留在运行记录里。
            </p>
            <button
              disabled={trying}
              onClick={() => void tryExample()}
              className="mt-3 text-left text-[14px] text-accent underline decoration-accent/30 underline-offset-[3px] hover:decoration-accent disabled:opacity-50"
            >
              试试：{EXAMPLE}
            </button>
          </div>

          <div className="mt-6 space-y-3">
            {!tasks ? (
              <Loading />
            ) : tasks.length === 0 ? (
              <Empty>还没有定时任务</Empty>
            ) : (
              tasks.map((t) => (
                <Card key={t.id} className={cx("p-5", !t.enabled && "opacity-70")}>
                  <div className="flex items-start gap-3.5">
                    <span
                      className={cx(
                        "grid h-10 w-10 shrink-0 place-items-center rounded-xl",
                        t.enabled ? "bg-accent-soft text-accent" : "bg-sunken text-faint",
                      )}
                    >
                      <Clock className="h-5 w-5" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-[15px] font-medium">{t.name}</span>
                        <Badge tone={t.enabled ? "ok" : "neutral"}>
                          {t.enabled ? "运行中" : "已暂停"}
                        </Badge>
                        <span className="ml-auto">
                          <Switch
                            label={t.enabled ? "暂停" : "恢复"}
                            checked={t.enabled}
                            disabled={!!busy}
                            onChange={() => void act(t, "toggle")}
                          />
                        </span>
                      </div>
                      <div className="mt-1 text-[14px] text-muted">
                        {t.schedule} · 结果{resultText(t)}
                      </div>
                      <p className="mt-2 line-clamp-2 text-[13.5px] leading-relaxed text-faint">
                        {t.prompt}
                      </p>
                      <div className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-[12.5px] text-faint">
                        <span>下次：{t.enabled ? fmtWhen(t.nextRunAt) : "—"}</span>
                        <span>
                          上次：{fmtWhen(t.lastRun?.at ?? null)}
                          <Note note={runNote(t.lastRun)} />
                        </span>
                        <a
                          href={`/c/${t.conversationId}`}
                          onClick={linkClick(`/c/${t.conversationId}`)}
                          className="text-accent hover:underline"
                        >
                          运行记录
                        </a>
                      </div>
                    </div>
                  </div>
                  <div className="mt-4 flex justify-end gap-2 border-t border-line pt-3">
                    <IconButton
                      label="删除"
                      onClick={() => void act(t, "delete")}
                      disabled={!!busy}
                      className="mr-auto hover:text-bad"
                    >
                      <Trash className="h-4 w-4" />
                    </IconButton>
                    <Button
                      size="sm"
                      onClick={() => void act(t, "run")}
                      loading={busy === t.id + "run"}
                      disabled={!!busy}
                    >
                      立即运行
                    </Button>
                  </div>
                </Card>
              ))
            )}
          </div>
        </div>
      </div>
    </>
  );
}
