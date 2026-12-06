// The admin console's server data: queries and the changes that refresh them.

import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { chatKeys } from "@/features/chat";
import { taskKeys, type ScheduledTask } from "@/features/tasks";
import { api } from "@/lib/api";
import type { AtlasData } from "./atlas/types";
import type { Connector, ConnectorDetail, ConnectorInput, Template, TestResult, ToolChange } from "./connectors/types";
import type { Edition, FeishuDetail, IntegrationList } from "./integrations/types";
import type {
  CubeTemplate,
  FoundSkill,
  RecommendedSkill,
  SandboxInput,
  SandboxOverview,
  SandboxSettings,
  Skill,
  SkillDetail,
  SkillFileContent,
  SkillProfile,
  Spec,
} from "./sandbox/types";
import type { Agent, AuditRow, Member, Overview, ToolCatalog } from "./types";
import type { Persona } from "@/features/persona";

export const adminKeys = {
  all: ["admin"] as const,
  overview: (days: number) => ["admin", "overview", days] as const,
  tools: ["admin", "tools"] as const,
  agents: ["admin", "agents"] as const,
  audit: (filter: AuditFilter) => ["admin", "audit", filter.tool ?? "", filter.connector ?? ""] as const,
  members: ["admin", "members"] as const,
  tasks: ["admin", "tasks"] as const,
  atlas: (days: number) => ["admin", "atlas", days] as const,
  integrations: ["admin", "integrations"] as const,
  feishu: ["admin", "integrations", "feishu"] as const,
  connectors: ["admin", "connectors"] as const,
  connector: (id: string) => ["admin", "connectors", id] as const,
  templates: ["admin", "connector-templates"] as const,
  departments: ["admin", "departments"] as const,
  sandbox: ["admin", "sandbox"] as const,
  skills: ["admin", "skills"] as const,
  skill: (name: string) => ["admin", "skills", "detail", name] as const,
  recommendedSkills: ["admin", "skills", "recommended"] as const,
  skillFile: (name: string, path: string) => ["admin", "skills", "file", name, path] as const,
  sandboxTemplates: ["admin", "sandbox-templates"] as const,
};

export interface AuditFilter {
  tool?: string;
  /** A connector's slug: only its tools. */
  connector?: string;
}

export const useOverview = (days: number) =>
  useQuery({ queryKey: adminKeys.overview(days), queryFn: () => api<Overview>(`/api/admin/overview?days=${days}`) });

/** Built-in tools, and each connector's enabled tools (refreshed when connectors change). */
export const useTools = () => useQuery({ queryKey: adminKeys.tools, queryFn: () => api<ToolCatalog>("/api/admin/tools") });

export const useAgents = () => useQuery({ queryKey: adminKeys.agents, queryFn: () => api<Agent[]>("/api/admin/agents") });

/** A persona of null on a new agent: the server picks one. */
export type AgentChange = Partial<Pick<Agent, "name" | "description" | "systemPrompt" | "tools" | "model" | "skills" | "computer" | "maxTurns">> & { persona?: Persona | null };

/** Creates an agent (no id) or changes some of its fields. Agents show up in several places, all refreshed. */
export function useSaveAgent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: AgentChange & { id?: string }) =>
      id ? api<Agent>(`/api/admin/agents/${id}`, { method: "PUT", body }) : api<Agent>("/api/admin/agents", { body }),
    onSuccess: (a) => {
      // The saved agent is in the list at once (a new one's page opens right after), then the list is refetched.
      qc.setQueryData<Agent[]>(adminKeys.agents, (list) => (list ? (list.some((x) => x.id === a.id) ? list.map((x) => (x.id === a.id ? a : x)) : [...list, a]) : list));
      void qc.invalidateQueries({ queryKey: adminKeys.agents });
      // Which agents use which skills shows on the skills pages.
      void qc.invalidateQueries({ queryKey: adminKeys.skills });
      void qc.invalidateQueries({ queryKey: adminKeys.feishu });
      void qc.invalidateQueries({ queryKey: chatKeys.agents });
    },
  });
}

export const AUDIT_PAGE = 50;

/** Tool calls, newest first, a page at a time (each page continues before the last row's time). */
export const useAudit = (filter: AuditFilter) =>
  useInfiniteQuery({
    queryKey: adminKeys.audit(filter),
    initialPageParam: "",
    queryFn: ({ pageParam }) => {
      const q = new URLSearchParams({
        limit: String(AUDIT_PAGE),
        ...(filter.tool ? { tool: filter.tool } : {}),
        ...(filter.connector ? { connector: filter.connector } : {}),
        ...(pageParam ? { before: pageParam } : {}),
      });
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

// Connectors (MCP servers).

export const useConnectors = () => useQuery({ queryKey: adminKeys.connectors, queryFn: () => api<Connector[]>("/api/admin/connectors") });

export const useConnector = (id: string) =>
  useQuery({ queryKey: adminKeys.connector(id), queryFn: () => api<ConnectorDetail>(`/api/admin/connectors/${id}`) });

export const useTemplates = () =>
  useQuery({ queryKey: adminKeys.templates, queryFn: () => api<Template[]>("/api/admin/connectors/templates"), staleTime: Infinity });

/** The Feishu org chart, for limiting who may use a connector (needs a contacts scope). */
export const useDepartments = (enabled: boolean) =>
  useQuery({
    queryKey: adminKeys.departments,
    queryFn: () => api<{ id: string; name: string; parentId: string }[]>("/api/admin/connectors/departments"),
    enabled,
    retry: false,
  });

/** After a connector changes: its page, the list, and what agents and the atlas show of it. */
function refreshConnectors(qc: ReturnType<typeof useQueryClient>, detail?: ConnectorDetail) {
  if (detail) qc.setQueryData(adminKeys.connector(detail.id), detail);
  void qc.invalidateQueries({ queryKey: adminKeys.connectors });
  void qc.invalidateQueries({ queryKey: adminKeys.tools });
  void qc.invalidateQueries({ queryKey: adminKeys.agents });
}

export function useCreateConnector() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: ConnectorInput) => api<Connector>("/api/admin/connectors", { body }),
    onSuccess: () => refreshConnectors(qc),
  });
}

export function useUpdateConnector(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: ConnectorInput) => api<ConnectorDetail>(`/api/admin/connectors/${id}`, { method: "PUT", body }),
    onSuccess: (d) => refreshConnectors(qc, d),
  });
}

export function useDeleteConnector() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api(`/api/admin/connectors/${id}`, { method: "DELETE" }),
    onSuccess: () => refreshConnectors(qc),
  });
}

/** Connects as the admin and fetches the tools; the page then shows what changed. */
export function useTestConnector(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api<TestResult>(`/api/admin/connectors/${id}/test`, { method: "POST" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.connector(id) });
      refreshConnectors(qc);
    },
  });
}

export function useSaveConnectorTools(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (tools: ToolChange[]) => api<ConnectorDetail>(`/api/admin/connectors/${id}/tools`, { method: "PUT", body: { tools } }),
    onSuccess: (d) => refreshConnectors(qc, d),
  });
}

// Sandboxes (the agents' computer).

export const useSandbox = () => useQuery({ queryKey: adminKeys.sandbox, queryFn: () => api<SandboxOverview>("/api/admin/sandbox"), refetchInterval: 15_000 });

export function useSaveSandbox() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: SandboxInput) => api("/api/admin/sandbox", { method: "PUT", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.sandbox });
      // Another service address or key may list other templates.
      void qc.invalidateQueries({ queryKey: adminKeys.sandboxTemplates });
    },
  });
}

/** Checks the service answers, without saving (an empty key = the stored one). */
export const useTestSandbox = () => useMutation({ mutationFn: (body: SandboxInput) => api("/api/admin/sandbox/test", { body }) });

export function useDestroySandbox() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (conversationId: string) => api(`/api/admin/sandbox/${conversationId}`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: adminKeys.sandbox }),
  });
}

/** The templates on the sandbox service, for picking specs. */
export const useSandboxTemplates = (enabled: boolean) =>
  useQuery({ queryKey: adminKeys.sandboxTemplates, queryFn: () => api<CubeTemplate[]>("/api/admin/sandbox/templates"), enabled });

export function useSaveSpecs() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { specs: Spec[]; default: string }) => api<SandboxSettings>("/api/admin/sandbox/specs", { method: "PUT", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: adminKeys.sandbox }),
  });
}

// Skills for the agents' computer.

/** Skills; while one installed in the last few minutes still has no profile (the server is writing it), asks again. */
export const useSkills = () =>
  useQuery({
    queryKey: adminKeys.skills,
    queryFn: () => api<Skill[]>("/api/admin/skills"),
    refetchInterval: (q) => (q.state.data?.some((s) => !s.profile && Date.now() - Date.parse(s.updatedAt ?? "") < 5 * 60_000) ? 4000 : false),
  });

/** Lists the skills in a GitHub / skills.sh source without installing. */
export const usePreviewSkills = () => useMutation({ mutationFn: (source: string) => api<FoundSkill[]>("/api/admin/skills/preview", { body: { source } }) });

function useSkillChange<T, R = unknown>(fn: (v: T) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation<R, Error, T>({ mutationFn: fn, onSuccess: () => void qc.invalidateQueries({ queryKey: adminKeys.skills }) });
}

export const useInstallSkills = () => useSkillChange((v: { source: string; names: string[] }) => api<FoundSkill[]>("/api/admin/skills/install", { body: v }));

export const useUploadSkills = () =>
  useSkillChange(async (file: File) => {
    const form = new FormData();
    form.append("file", file, file.name);
    const res = await fetch("/api/admin/skills/upload", { method: "POST", body: form });
    const body = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(body.message ?? "上传失败");
    return body as FoundSkill[];
  });

export const useToggleSkill = () =>
  useSkillChange((s: { skill: Skill; enabled: boolean }) => api(`/api/admin/skills/${s.skill.id}`, { method: "PUT", body: { enabled: s.enabled } }));

export const useRecommendedSkills = (enabled: boolean) =>
  useQuery({ queryKey: adminKeys.recommendedSkills, queryFn: () => api<RecommendedSkill[]>("/api/admin/skills/recommended"), enabled });

export const useUpdateSkill = () => useSkillChange((id: string) => api(`/api/admin/skills/${id}/update`, { body: {} }));

export const useDeleteSkill = () => useSkillChange((id: string) => api(`/api/admin/skills/${id}`, { method: "DELETE" }));

const byName = (name: string) => `/api/admin/skills/by-name/${encodeURIComponent(name)}`;

/** One skill; asks again while its profile is being written (as useSkills does). */
export const useSkill = (name: string) =>
  useQuery({
    queryKey: adminKeys.skill(name),
    queryFn: () => api<SkillDetail>(byName(name)),
    refetchInterval: (q) => (q.state.data && !q.state.data.profile && Date.now() - Date.parse(q.state.data.updatedAt ?? "") < 5 * 60_000 ? 4000 : false),
  });

export const useSkillFile = (name: string, path: string | null) =>
  useQuery({
    queryKey: adminKeys.skillFile(name, path ?? ""),
    queryFn: () => api<SkillFileContent>(`${byName(name)}/file?path=${encodeURIComponent(path!)}`),
    enabled: !!path,
  });

/** Which agents may use a skill; their skill lists change, so agents are refreshed too. */
export function useSetSkillAgents(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (agentIds: string[]) => api(`${byName(name)}/agents`, { method: "PUT", body: { agentIds } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.skills });
      void qc.invalidateQueries({ queryKey: adminKeys.agents });
    },
  });
}

export const useSetSkillProfile = (name: string) =>
  useSkillChange((p: SkillProfile) => api<SkillProfile>(`${byName(name)}/profile`, { method: "PUT", body: p }));

/** Writes the profile again: the recommended one, or by the model. */
export const useRewriteSkillProfile = (name: string) => useSkillChange(() => api<SkillProfile>(`${byName(name)}/profile/rewrite`, { body: {} }));
