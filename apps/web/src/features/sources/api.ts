import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { Source } from "./types";

/** 已结束工具调用的输出不可变，按来源只拉取一次；加载失败时回退到摘要 excerpt。 */
export function useSourceText(s: Source | undefined): string | undefined {
  const q = useQuery({
    queryKey: ["toolOutput", s?.conversationId, s?.toolCallId],
    queryFn: () => api<{ text: string }>(`/api/conversations/${s!.conversationId}/tool-calls/${encodeURIComponent(s!.toolCallId)}`).then((r) => r.text),
    enabled: !!s,
    staleTime: Infinity,
  });
  return q.isError ? s?.excerpt : q.data;
}
