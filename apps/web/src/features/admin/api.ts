import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { meKey } from "@/features/auth";
import { chatKeys } from "@/features/chat";
import type { Persona } from "@/features/persona";
import { TASKS_REFRESH, taskKeys, type ScheduledTask } from "@/features/tasks";
import { api } from "@/lib/api";

import type { AtlasData } from "./atlas/types";
import type {
  Connector,
  ConnectorDetail,
  ConnectorInput,
  Template,
  TestResult,
  ToolChange,
} from "./connectors/types";
import type { Edition, FeishuDetail, IntegrationList } from "./integrations/types";
import type {
  CubeTemplate,
  SandboxInput,
  SandboxOverview,
  SandboxSettings,
  Spec,
} from "./sandbox/types";
import type { Provider, ProviderInput, SignInSettings, SignInSettingsInput } from "./signin/types";
import type {
  FoundSkill,
  RecommendedSkill,
  Skill,
  SkillDetail,
  SkillFileContent,
  SkillProfile,
} from "./skills/types";
import type { Agent, AuditRow, Member, Overview, ToolCatalog } from "./types";

export const adminKeys = {
  all: ["admin"] as const,
  overview: (days: number) => ["admin", "overview", days] as const,
  tools: ["admin", "tools"] as const,
  agents: ["admin", "agents"] as const,
  models: ["admin", "models"] as const,
  audit: (filter: AuditFilter) =>
    ["admin", "audit", filter.tool ?? "", filter.feishu ?? "", filter.connector ?? ""] as const,
  members: ["admin", "members"] as const,
  signIn: ["admin", "sign-in"] as const,
  tasks: ["admin", "tasks"] as const,
  atlas: (days: number) => ["admin", "atlas", days] as const,
  integrations: ["admin", "integrations"] as const,
  feishu: ["admin", "integrations", "feishu"] as const,
  connectors: ["admin", "connectors"] as const,
  connector: (id: string) => ["admin", "connectors", id] as const,
  templates: ["admin", "connector-templates"] as const,
  sandbox: ["admin", "sandbox"] as const,
  skills: ["admin", "skills"] as const,
  skill: (name: string) => ["admin", "skills", "detail", name] as const,
  recommendedSkills: ["admin", "skills", "recommended"] as const,
  skillFile: (name: string, path: string) => ["admin", "skills", "file", name, path] as const,
  sandboxTemplates: ["admin", "sandbox-templates"] as const,
};

/** 最多用一种。 */
interface AuditFilter {
  tool?: string;
  /** 全部飞书工具。 */
  feishu?: "1";
  connector?: string;
}

export const useOverview = (days: number) =>
  useQuery({
    queryKey: adminKeys.overview(days),
    queryFn: () => api<Overview>(`/api/admin/overview?days=${days}`),
  });

export const useTools = () =>
  useQuery({ queryKey: adminKeys.tools, queryFn: () => api<ToolCatalog>("/api/admin/tools") });

export const useAgents = () =>
  useQuery({ queryKey: adminKeys.agents, queryFn: () => api<Agent[]>("/api/admin/agents") });

/** 新建时传 null 表示由服务端自动分配形象。 */
type AgentChange = Partial<
  Pick<
    Agent,
    | "name"
    | "description"
    | "systemPrompt"
    | "tools"
    | "modelId"
    | "skills"
    | "computer"
    | "maxTurns"
  >
> & {
  persona?: Persona | null;
};

export function useSaveAgent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: AgentChange & { id?: string }) =>
      id
        ? api<Agent>(`/api/admin/agents/${id}`, { method: "PUT", body })
        : api<Agent>("/api/admin/agents", { body }),
    onSuccess: (a) => {
      // 保存后立即写入列表缓存（新建保存后会马上跳往详情页），再触发后台重新拉取。
      qc.setQueryData<Agent[]>(adminKeys.agents, (list) =>
        list
          ? list.some((x) => x.id === a.id)
            ? list.map((x) => (x.id === a.id ? a : x))
            : [...list, a]
          : list,
      );
      void qc.invalidateQueries({ queryKey: adminKeys.agents });
      // 模型页显示每个模型被几个智能体使用。
      void qc.invalidateQueries({ queryKey: adminKeys.models });
      // 技能详情页会展示使用该技能的智能体列表。
      void qc.invalidateQueries({ queryKey: adminKeys.skills });
      void qc.invalidateQueries({ queryKey: adminKeys.feishu });
      void qc.invalidateQueries({ queryKey: chatKeys.agents });
    },
  });
}

const AUDIT_PAGE = 50;

export const useAudit = (filter: AuditFilter) =>
  useInfiniteQuery({
    queryKey: adminKeys.audit(filter),
    initialPageParam: "",
    queryFn: ({ pageParam }) => {
      const q = new URLSearchParams({
        limit: String(AUDIT_PAGE),
        ...(filter.tool ? { tool: filter.tool } : {}),
        ...(filter.feishu ? { feishu: filter.feishu } : {}),
        ...(filter.connector ? { connector: filter.connector } : {}),
        ...(pageParam ? { before: pageParam } : {}),
      });
      return api<AuditRow[]>(`/api/admin/audit?${q}`);
    },
    getNextPageParam: (last) => (last.length === AUDIT_PAGE ? last.at(-1)!.at : undefined),
  });

export const useMembers = () =>
  useQuery({ queryKey: adminKeys.members, queryFn: () => api<Member[]>("/api/admin/users") });

export function useUpdateMember() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: { id: string; role?: string; status?: string }) =>
      api(`/api/admin/users/${id}`, { method: "PUT", body }),
    onSuccess: () => qc.invalidateQueries({ queryKey: adminKeys.members }),
  });
}

export function useCreateAccount() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string; email: string; password: string; role: string }) =>
      api<{ id: string }>("/api/admin/users", { body }),
    onSuccess: () => qc.invalidateQueries({ queryKey: adminKeys.members }),
  });
}

/** 密码留空则保留原密码不变。 */
export function useSetAccount() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: { id: string; email: string; password: string }) =>
      api(`/api/admin/users/${id}/account`, { method: "PUT", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.members });
      void qc.invalidateQueries({ queryKey: meKey });
    },
  });
}

export function useRemovePassword() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api(`/api/admin/users/${id}/password`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.members });
      void qc.invalidateQueries({ queryKey: meKey });
    },
  });
}

export const useSignInSettings = () =>
  useQuery({
    queryKey: adminKeys.signIn,
    queryFn: () => api<SignInSettings>("/api/admin/sign-in"),
  });

export function useSaveSignInSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: SignInSettingsInput) => api("/api/admin/sign-in", { method: "PUT", body }),
    onSuccess: () => qc.invalidateQueries({ queryKey: adminKeys.signIn }),
  });
}

export function useSaveProvider() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: ProviderInput) =>
      api<Provider>("/api/admin/sign-in/oidc", { method: "PUT", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.signIn });
      void qc.invalidateQueries({ queryKey: adminKeys.members });
    },
  });
}

export function useDeleteProvider() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api("/api/admin/sign-in/oidc", { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.signIn });
      void qc.invalidateQueries({ queryKey: adminKeys.members });
    },
  });
}

export const useAdminTasks = () =>
  useQuery({
    queryKey: adminKeys.tasks,
    queryFn: () => api<ScheduledTask[]>("/api/admin/tasks"),
    refetchInterval: TASKS_REFRESH,
  });

export function useAdminTaskChange() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (c: { id: string; enabled: boolean } | { id: string; remove: true }) =>
      "remove" in c
        ? api(`/api/admin/tasks/${c.id}`, { method: "DELETE" })
        : api(`/api/admin/tasks/${c.id}`, { method: "PATCH", body: { enabled: c.enabled } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.tasks });
      void qc.invalidateQueries({ queryKey: taskKeys.mine });
    },
  });
}

export const useAtlas = (days: number) =>
  useQuery({
    queryKey: adminKeys.atlas(days),
    queryFn: () => api<AtlasData>(`/api/admin/atlas?days=${days}`),
  });

export const useIntegrations = () =>
  useQuery({
    queryKey: adminKeys.integrations,
    queryFn: () => api<IntegrationList>("/api/admin/integrations"),
  });

export const useFeishu = () =>
  useQuery({
    queryKey: adminKeys.feishu,
    queryFn: () => api<FeishuDetail>("/api/admin/integrations/feishu"),
  });

interface FeishuConfig {
  appId?: string;
  appSecret?: string;
  edition?: Edition;
  agentId?: string;
  enabled?: boolean;
}

function useFeishuChange<T>(save: (v: T) => Promise<FeishuDetail>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: save,
    onSuccess: (d) => {
      qc.setQueryData(adminKeys.feishu, d);
      void qc.invalidateQueries({ queryKey: adminKeys.integrations });
      void qc.invalidateQueries({ queryKey: adminKeys.tools });
      // 首次接入时，回复飞书消息的智能体会加上只读的飞书工具。
      void qc.invalidateQueries({ queryKey: adminKeys.agents });
    },
  });
}

export const useSaveFeishu = () =>
  useFeishuChange((body: FeishuConfig) =>
    api<FeishuDetail>("/api/admin/integrations/feishu", { method: "PUT", body }),
  );

export const useSaveFeishuTool = () =>
  useFeishuChange(({ name, ...body }: { name: string; enabled: boolean; note: string }) =>
    api<FeishuDetail>(`/api/admin/integrations/feishu/tools/${name}`, { method: "PUT", body }),
  );

export const useSaveFeishuInstructions = () =>
  useFeishuChange((instructions: string) =>
    api<FeishuDetail>("/api/admin/integrations/feishu/instructions", {
      method: "PUT",
      body: { instructions },
    }),
  );

interface FeishuTest {
  ok: boolean;
  bot?: { name: string };
  error?: string;
}

/** 不保存配置直接校验凭据；字段留空时沿用已保存的值。 */
export const useTestFeishu = () =>
  useMutation({
    mutationFn: (body: FeishuConfig) =>
      api<FeishuTest>("/api/admin/integrations/feishu/test", { body }),
  });

export const useConnectors = () =>
  useQuery({
    queryKey: adminKeys.connectors,
    queryFn: () => api<Connector[]>("/api/admin/connectors"),
  });

export const useConnector = (id: string) =>
  useQuery({
    queryKey: adminKeys.connector(id),
    queryFn: () => api<ConnectorDetail>(`/api/admin/connectors/${id}`),
  });

export const useTemplates = () =>
  useQuery({
    queryKey: adminKeys.templates,
    queryFn: () => api<Template[]>("/api/admin/connectors/templates"),
    staleTime: Infinity,
  });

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
    mutationFn: (body: ConnectorInput) =>
      api<ConnectorDetail>(`/api/admin/connectors/${id}`, { method: "PUT", body }),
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
    mutationFn: (tools: ToolChange[]) =>
      api<ConnectorDetail>(`/api/admin/connectors/${id}/tools`, { method: "PUT", body: { tools } }),
    onSuccess: (d) => refreshConnectors(qc, d),
  });
}

export const useSandbox = () =>
  useQuery({
    queryKey: adminKeys.sandbox,
    queryFn: () => api<SandboxOverview>("/api/admin/sandbox"),
    refetchInterval: 15_000,
  });

export function useSaveSandbox() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: SandboxInput) => api("/api/admin/sandbox", { method: "PUT", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.sandbox });
      // 更换服务地址或密钥后，可用模板列表可能随之变化。
      void qc.invalidateQueries({ queryKey: adminKeys.sandboxTemplates });
    },
  });
}

/** 不保存配置直接测试服务连通性；apiKey 留空时沿用已保存的值。 */
export const useTestSandbox = () =>
  useMutation({ mutationFn: (body: SandboxInput) => api("/api/admin/sandbox/test", { body }) });

export function useDestroySandbox() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (conversationId: string) =>
      api(`/api/admin/sandbox/${conversationId}`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: adminKeys.sandbox }),
  });
}

export const useSandboxTemplates = (enabled: boolean) =>
  useQuery({
    queryKey: adminKeys.sandboxTemplates,
    queryFn: () => api<CubeTemplate[]>("/api/admin/sandbox/templates"),
    enabled,
  });

export function useSaveSpecs() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { specs: Spec[]; default: string }) =>
      api<SandboxSettings>("/api/admin/sandbox/specs", { method: "PUT", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: adminKeys.sandbox }),
  });
}

/** 获取技能列表；若 5 分钟内新装技能尚无 profile（服务端仍在生成简介），则每 4 秒轮询一次。 */
export const useSkills = () =>
  useQuery({
    queryKey: adminKeys.skills,
    queryFn: () => api<Skill[]>("/api/admin/skills"),
    refetchInterval: (q) =>
      q.state.data?.some(
        (s) => !s.profile && Date.now() - Date.parse(s.updatedAt ?? "") < 5 * 60_000,
      )
        ? 4000
        : false,
  });

export const usePreviewSkills = () =>
  useMutation({
    mutationFn: (source: string) =>
      api<FoundSkill[]>("/api/admin/skills/preview", { body: { source } }),
  });

function useSkillChange<T, R = unknown>(fn: (v: T) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation<R, Error, T>({
    mutationFn: fn,
    onSuccess: () => void qc.invalidateQueries({ queryKey: adminKeys.skills }),
  });
}

export const useInstallSkills = () =>
  useSkillChange((v: { source: string; names: string[] }) =>
    api<FoundSkill[]>("/api/admin/skills/install", { body: v }),
  );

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
  useSkillChange((s: { skill: Skill; enabled: boolean }) =>
    api(`/api/admin/skills/${s.skill.id}`, { method: "PUT", body: { enabled: s.enabled } }),
  );

export const useRecommendedSkills = (enabled: boolean) =>
  useQuery({
    queryKey: adminKeys.recommendedSkills,
    queryFn: () => api<RecommendedSkill[]>("/api/admin/skills/recommended"),
    enabled,
  });

export const useUpdateSkill = () =>
  useSkillChange((id: string) => api(`/api/admin/skills/${id}/update`, { body: {} }));

export const useDeleteSkill = () =>
  useSkillChange((id: string) => api(`/api/admin/skills/${id}`, { method: "DELETE" }));

const byName = (name: string) => `/api/admin/skills/by-name/${encodeURIComponent(name)}`;

export const useSkill = (name: string) =>
  useQuery({
    queryKey: adminKeys.skill(name),
    queryFn: () => api<SkillDetail>(byName(name)),
    refetchInterval: (q) =>
      q.state.data &&
      !q.state.data.profile &&
      Date.now() - Date.parse(q.state.data.updatedAt ?? "") < 5 * 60_000
        ? 4000
        : false,
  });

export const useSkillFile = (name: string, path: string | null) =>
  useQuery({
    queryKey: adminKeys.skillFile(name, path ?? ""),
    queryFn: () => api<SkillFileContent>(`${byName(name)}/file?path=${encodeURIComponent(path!)}`),
    enabled: !!path,
  });

export function useSetSkillAgents(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (agentIds: string[]) =>
      api(`${byName(name)}/agents`, { method: "PUT", body: { agentIds } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminKeys.skills });
      void qc.invalidateQueries({ queryKey: adminKeys.agents });
    },
  });
}

export const useSetSkillProfile = (name: string) =>
  useSkillChange((p: SkillProfile) =>
    api<SkillProfile>(`${byName(name)}/profile`, { method: "PUT", body: p }),
  );

export const useRewriteSkillProfile = (name: string) =>
  useSkillChange(() => api<SkillProfile>(`${byName(name)}/profile/rewrite`, { body: {} }));
