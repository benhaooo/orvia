// The admin console's server data: queries and the changes that refresh them.

import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { chatKeys } from "@/features/chat";
import { taskKeys, type ScheduledTask } from "@/features/tasks";
import { api } from "@/lib/api";
import type { AtlasData } from "./atlas/types";
import type { Edition, FeishuDetail, IntegrationList } from "./integrations/types";
import type { Agent, AuditRow, Member, Overview, ToolInfo } from "./types";

export const adminKeys = {
  all: ["admin"] as const,
  overview: (days: number) => ["admin", "overview", days] as const,
  tools: ["admin", "tools"] as const,
  agents: ["admin", "agents"] as const,
  audit: (tool: string) => ["admin", "audit", tool] as const,
  members: ["admin", "members"] as const,
  tasks: ["admin", "tasks"] as const,
  atlas: (days: number) => ["admin", "atlas", days] as const,
  integrations: ["admin", "integrations"] as const,
  feishu: ["admin", "integrations", "feishu"] as const,
};

export const useOverview = (days: number) =>
  useQuery({ queryKey: adminKeys.overview(days), queryFn: () => api<Overview>(`/api/admin/overview?days=${days}`) });

/** The tool catalog only changes with a new server version. */
export const useTools = () => useQuery({ queryKey: adminKeys.tools, queryFn: () => api<ToolInfo[]>("/api/admin/tools"), staleTime: Infinity });

export const useAgents = () => useQuery({ queryKey: adminKeys.agents, queryFn: () => api<Agent[]>("/api/admin/agents") });

export type AgentChange = Partial<Pick<Agent, "name" | "description" | "systemPrompt" | "tools">>;

/** Creates an agent (no id) or changes some of its fields. Agents show up in several places, all refreshed. */
export function useSaveAgent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: AgentChange & { id?: string }) =>
      id ? api<Agent>(`/api/admin/agents/${id}`, { method: "PUT", body }) : api<Agent>("/api/admin/agents", { body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.agents });
      void qc.invalidateQueries({ queryKey: adminKeys.feishu });
      void qc.invalidateQueries({ queryKey: chatKeys.agents });
    },
  });
}

export const AUDIT_PAGE = 50;

/** Tool calls, newest first, a page at a time (each page continues before the last row's time). */
export const useAudit = (tool: string) =>
  useInfiniteQuery({
    queryKey: adminKeys.audit(tool),
    initialPageParam: "",
    queryFn: ({ pageParam }) => {
      const q = new URLSearchParams({ limit: String(AUDIT_PAGE), ...(tool ? { tool } : {}), ...(pageParam ? { before: pageParam } : {}) });
      return api<AuditRow[]>(`/api/admin/audit?${q}`);
    },
    getNextPageParam: (last) => (last.length === AUDIT_PAGE ? last.at(-1)!.at : undefined),
  });

export const useMembers = () => useQuery({ queryKey: adminKeys.members, queryFn: () => api<Member[]>("/api/admin/users") });

export function useUpdateMember() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: { id: string; role?: string; status?: string }) => api(`/api/admin/users/${id}`, { method: "PUT", body }),
    onSuccess: () => qc.invalidateQueries({ queryKey: adminKeys.members }),
  });
}

export const useAdminTasks = () => useQuery({ queryKey: adminKeys.tasks, queryFn: () => api<ScheduledTask[]>("/api/admin/tasks") });

/** Pause, resume or delete any task of the company. Owners see it on their own page too. */
export function useAdminTaskChange() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (c: { id: string; enabled: boolean } | { id: string; remove: true }) =>
      "remove" in c ? api(`/api/admin/tasks/${c.id}`, { method: "DELETE" }) : api(`/api/admin/tasks/${c.id}`, { method: "PATCH", body: { enabled: c.enabled } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.tasks });
      void qc.invalidateQueries({ queryKey: taskKeys.mine });
    },
  });
}

export const useAtlas = (days: number) => useQuery({ queryKey: adminKeys.atlas(days), queryFn: () => api<AtlasData>(`/api/admin/atlas?days=${days}`) });

export const useIntegrations = () => useQuery({ queryKey: adminKeys.integrations, queryFn: () => api<IntegrationList>("/api/admin/integrations") });

export const useFeishu = () => useQuery({ queryKey: adminKeys.feishu, queryFn: () => api<FeishuDetail>("/api/admin/integrations/feishu") });

export interface FeishuConfig {
  appId?: string;
  appSecret?: string;
  edition?: Edition;
  agentId?: string;
  userScopes?: string[];
  enabled?: boolean;
}

/** Saves Feishu's configuration (any subset); the answer is the new detail. */
export function useSaveFeishu() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: FeishuConfig) => api<FeishuDetail>("/api/admin/integrations/feishu", { method: "PUT", body }),
    onSuccess: (d) => {
      qc.setQueryData(adminKeys.feishu, d);
      void qc.invalidateQueries({ queryKey: adminKeys.integrations });
    },
  });
}

export interface FeishuTest {
  ok: boolean;
  bot?: { name: string };
  error?: string;
}

/** Checks credentials without saving (empty = the stored ones). */
export const useTestFeishu = () =>
  useMutation({ mutationFn: (body: FeishuConfig) => api<FeishuTest>("/api/admin/integrations/feishu/test", { body }) });
