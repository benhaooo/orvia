import { resultText, runNote, type ScheduledTask } from "@/features/tasks";
import { fmtWhen } from "@/lib/format";
import {
  Badge,
  Card,
  Empty,
  IconButton,
  Loading,
  Switch,
  Table,
  Td,
  Th,
  Tooltip,
  Tr,
  confirmDialog,
  cx,
  toast,
} from "@/ui";
import { Trash } from "@/ui/icons";

import { useAdminTaskChange, useAdminTasks } from "../api";
import { Page } from "../Page";

function LastRunBadge({ task }: { task: ScheduledTask }) {
  const note = runNote(task.lastRun);
  if (!note) return null;
  return (
    <Tooltip content={note.detail && <span className="block max-w-[320px]">{note.detail}</span>}>
      <div className="mt-1 w-fit">
        <Badge tone={note.tone}>{note.label}</Badge>
      </div>
    </Tooltip>
  );
}

export function AdminTasks() {
  const { data: rows } = useAdminTasks();
  const change = useAdminTaskChange();

  async function setEnabled(t: ScheduledTask, enabled: boolean) {
    try {
      await change.mutateAsync({ id: t.id, enabled });
      toast(enabled ? `已恢复「${t.name}」` : `已暂停「${t.name}」`);
    } catch (e) {
      toast((e as Error).message, "error");
    }
  }
  async function remove(t: ScheduledTask) {
    const ok = await confirmDialog({
      title: `删除「${t.ownerName}」的定时任务「${t.name}」？`,
      body: "删除后不再运行，已有的运行记录保留。",
      confirmLabel: "删除",
      danger: true,
    });
    if (!ok) return;
    try {
      await change.mutateAsync({ id: t.id, remove: true });
      toast("已删除");
    } catch (e) {
      toast((e as Error).message, "error");
    }
  }

  return (
    <Page
      title="定时任务"
      desc="员工在对话里创建的定时任务。每个任务以创建人的权限运行，结果留在网页，也可以发到飞书。"
    >
      <Card className="overflow-hidden">
        {!rows ? (
          <Loading />
        ) : rows.length === 0 ? (
          <Empty>还没有人创建定时任务</Empty>
        ) : (
          <Table minWidth={780}>
            <thead>
              <Tr>
                <Th>任务</Th>
                <Th>创建人</Th>
                <Th>时间</Th>
                <Th>结果</Th>
                <Th>上次运行</Th>
                <Th>启用</Th>
                <Th />
              </Tr>
            </thead>
            <tbody>
              {rows.map((t) => (
                <Tr key={t.id} className={cx(!t.enabled && "opacity-60")}>
                  <Td className="max-w-[260px]">
                    <div className="font-medium">{t.name}</div>
                    <Tooltip content={<span className="block max-w-[320px]">{t.prompt}</span>}>
                      <div className="truncate text-xs text-faint">{t.prompt}</div>
                    </Tooltip>
                  </Td>
                  <Td className="whitespace-nowrap">{t.ownerName}</Td>
                  <Td className="whitespace-nowrap text-muted">
                    {t.schedule}
                    <div className="text-xs text-faint">
                      下次 {t.enabled ? fmtWhen(t.nextRunAt) : "—"}
                    </div>
                  </Td>
                  <Td className="whitespace-nowrap">{resultText(t)}</Td>
                  <Td className="whitespace-nowrap text-muted">
                    {fmtWhen(t.lastRun?.at ?? null)}
                    <LastRunBadge task={t} />
                  </Td>
                  <Td>
                    <Switch
                      label="启用"
                      checked={t.enabled}
                      onChange={(v) => void setEnabled(t, v)}
                    />
                  </Td>
                  <Td className="text-right">
                    <IconButton
                      label="删除"
                      onClick={() => void remove(t)}
                      className="hover:text-bad"
                    >
                      <Trash className="h-4 w-4" />
                    </IconButton>
                  </Td>
                </Tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
    </Page>
  );
}
