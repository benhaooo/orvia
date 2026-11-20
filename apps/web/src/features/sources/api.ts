// The full output of a tool call behind a source (the live stream carries a shortened copy).

import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { Source } from "./types";

/** A finished tool call's output never changes; fetched once per source. Falls back to the excerpt if it can't load. */
export function useSourceText(s: Source | undefined): string | undefined {
  const q = useQuery({
    queryKey: ["toolOutput", s?.conversationId, s?.toolCallId],
    queryFn: () => api<{ text: string }>(`/api/conversations/${s!.conversationId}/tool-calls/${encodeURIComponent(s!.toolCallId)}`).then((r) => r.text),
    enabled: !!s,
    staleTime: Infinity,
  });
  return q.isError ? s?.excerpt : q.data;
}
