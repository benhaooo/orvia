import { api } from "@/lib/api";
import { queryClient } from "@/lib/query";

import type { TimelineSnapshot } from "../types";

export function fetchTimeline(id: string, before: string | null = null) {
  return queryClient.fetchQuery({
    queryKey: ["conversation-timeline", id, before],
    queryFn: () =>
      api<TimelineSnapshot>(
        `/api/conversations/${id}/timeline${before ? `?before=${before}` : ""}`,
        { cache: "no-store" },
      ),
    staleTime: 0,
    gcTime: 0,
  });
}
