import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { navigate } from "@/app/router";
import { api } from "@/lib/api";
import { toast } from "@/ui";

import { chatKeys } from "./keys";
import { useChat } from "./store";
import type { AgentSummary, ConversationFile, ConversationSummary } from "./types";

export const useAgentSummaries = () =>
  useQuery({ queryKey: chatKeys.agents, queryFn: () => api<AgentSummary[]>("/api/agents") });

export const useConversations = () =>
  useQuery({
    queryKey: chatKeys.conversations,
    queryFn: () => api<ConversationSummary[]>("/api/conversations"),
    staleTime: 10_000,
  });

export function useCurrentAgent() {
  const { data: agents = [], isSuccess } = useAgentSummaries();
  const picked = useChat((s) => s.agentId);
  const agent = agents.find((a) => a.id === picked) ?? agents[0];
  return { agents, agent, agentId: agent?.id ?? null, loaded: isSuccess };
}

export function useRenameConversation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, title }: { id: string; title: string }) =>
      api(`/api/conversations/${id}`, { method: "PATCH", body: { title } }),
    onSuccess: (_, { id, title }) =>
      qc.setQueryData<ConversationSummary[]>(chatKeys.conversations, (list) =>
        list?.map((c) => (c.id === id ? { ...c, title } : c)),
      ),
  });
}

export function useRemoveConversation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api(`/api/conversations/${id}`, { method: "DELETE" }),
    onSuccess: (_, id) => {
      qc.setQueryData<ConversationSummary[]>(chatKeys.conversations, (list) =>
        list?.filter((c) => c.id !== id),
      );
      if (useChat.getState().activeId === id) navigate("/");
    },
  });
}

export const useConversationFiles = (conversationId: string) =>
  useQuery({
    queryKey: chatKeys.files(conversationId),
    queryFn: () => api<ConversationFile[]>(`/api/conversations/${conversationId}/files`),
  });

export function useSaveToFeishu() {
  return useMutation({
    mutationFn: (id: string) =>
      api<{ url?: string; authUrl?: string; reason?: string }>(`/api/files/${id}/save-to-feishu`, {
        body: {},
      }),
    onSuccess: (r) => {
      if (r.authUrl) {
        toast(`${r.reason ?? "需要先授权"}，授权后再点一次`, "info");
        window.open(r.authUrl, "_blank", "noopener");
        return;
      }
      toast("已存到你的飞书云空间");
      if (r.url) window.open(r.url, "_blank", "noopener");
    },
    onError: (e) => toast(e.message, "error"),
  });
}
