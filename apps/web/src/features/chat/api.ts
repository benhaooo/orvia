// The chat side's server data: agents to talk to and the conversation list. The open conversation's live events
// are in the store (store.ts).

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { navigate } from "@/app/router";
import { api } from "@/lib/api";
import { chatKeys } from "./keys";
import { useChat } from "./store";
import type { AgentSummary, ConversationSummary } from "./types";

export const useAgentSummaries = () => useQuery({ queryKey: chatKeys.agents, queryFn: () => api<AgentSummary[]>("/api/agents") });

/** Titles and running dots come from the server; the store refreshes this list when a run starts or ends. */
export const useConversations = () =>
  useQuery({ queryKey: chatKeys.conversations, queryFn: () => api<ConversationSummary[]>("/api/conversations"), staleTime: 10_000 });

/** The agent picked in the rail (or the first one): the sidebar lists its conversations, new chats go to it. */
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

/** Deletes a web conversation; leaves it if it is open. */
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
