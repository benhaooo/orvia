// The employee's own scheduled tasks.

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { ScheduledTask } from "./types";

export const taskKeys = {
  mine: ["tasks"] as const,
  /** Admins see every task; changes here show there too. */
  admin: ["admin", "tasks"] as const,
};

export const useMyTasks = () => useQuery({ queryKey: taskKeys.mine, queryFn: () => api<ScheduledTask[]>("/api/tasks") });

export type TaskAction = "toggle" | "run" | "delete";

/** Pause or resume, run now, or delete one of the user's tasks. */
export function useTaskAction() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ task, action }: { task: ScheduledTask; action: TaskAction }) => {
      if (action === "toggle") return api(`/api/tasks/${task.id}`, { method: "PATCH", body: { enabled: !task.enabled } });
      if (action === "run") return api(`/api/tasks/${task.id}/run`, { body: {} });
      return api(`/api/tasks/${task.id}`, { method: "DELETE" });
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: taskKeys.mine });
      void qc.invalidateQueries({ queryKey: taskKeys.admin });
    },
  });
}
