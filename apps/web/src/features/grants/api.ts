// The connectors an employee authorized with their own account.

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";

export interface Grant {
  id: string;
  name: string;
  description: string;
  createdAt: string;
  updatedAt: string;
  expiresAt: string | null;
}

const key = ["me", "grants"] as const;

export const useGrants = (enabled: boolean) => useQuery({ queryKey: key, queryFn: () => api<Grant[]>("/api/me/connectors"), enabled });

export function useRevokeGrant() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api(`/api/me/connectors/${id}`, { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  });
}
