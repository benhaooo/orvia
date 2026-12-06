import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { navigate } from "@/app/router";
import { api } from "@/lib/api";
import { chatKeys } from "./keys";
import { useChat } from "./store";
import type { AgentSummary, ConversationSummary } from "./types";

export const useAgentSummaries = () => useQuery({ queryKey: chatKeys.agents, queryFn: () => api<AgentSummary[]>("/api/agents") });

export const useConversations = () =>
  useQuery({ queryKey: chatKeys.conversations, queryFn: () => api<ConversationSummary[]>("/api/conversations"), staleTime: 10_000 });

export function useCurrentAgent() {
  const { data: agents = [], isSuccess } = useAgentSummaries();
  const picked = useChat((s) => s.agentId);
  const agent = agents.find((a) => a.id === picked) ?? agents[0];
  return { agents, agent, agentId: agent?.id ?? null, loaded: isSuccess };
}

export function useRenameConversation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, title }: { id: string; title: string }) => api(`/api/conversations/${id}`, { method: "PATCH", body: { title } }),
    onSuccess: (_, { id, title }) =>
      qc.setQueryData<ConversationSummary[]>(chatKeys.conversations, (list) => list?.map((c) => (c.id === id ? { ...c, title } : c))),
  });
}

export function useRemoveConversation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api(`/api/conversations/${id}`, { method: "DELETE" }),
    onSuccess: (_, id) => {
      qc.setQueryData<ConversationSummary[]>(chatKeys.conversations, (list) => list?.filter((c) => c.id !== id));
      if (useChat.getState().activeId === id) navigate("/");
    },
  });
}
