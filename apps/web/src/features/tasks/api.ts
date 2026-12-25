import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/lib/api";

import type { ScheduledTask } from "./types";

export const taskKeys = {
  mine: ["tasks"] as const,
  /** 管理员视图会展示全部任务，此处的变更需同步失效该缓存。 */
  admin: ["admin", "tasks"] as const,
};

/** 任务随时可能到点运行或运行完，两个列表都按这个间隔刷新。 */
export const TASKS_REFRESH = 5_000;

export const useMyTasks = () =>
  useQuery({
    queryKey: taskKeys.mine,
    queryFn: () => api<ScheduledTask[]>("/api/tasks"),
    refetchInterval: TASKS_REFRESH,
  });

export type TaskAction = "toggle" | "run" | "delete";

export function useTaskAction() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ task, action }: { task: ScheduledTask; action: TaskAction }) => {
      if (action === "toggle")
        return api(`/api/tasks/${task.id}`, { method: "PATCH", body: { enabled: !task.enabled } });
      if (action === "run") return api(`/api/tasks/${task.id}/run`, { body: {} });
      return api(`/api/tasks/${task.id}`, { method: "DELETE" });
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: taskKeys.mine });
      void qc.invalidateQueries({ queryKey: taskKeys.admin });
    },
  });
}
