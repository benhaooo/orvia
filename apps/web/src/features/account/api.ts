import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/lib/api";

import type { Profile } from "./types";

const key = ["me", "account"] as const;

export const useProfile = () =>
  useQuery({ queryKey: key, queryFn: () => api<Profile>("/api/me/account") });

export function useUnlinkFeishu() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api("/api/me/feishu", { method: "DELETE" }),
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  });
}

/** 必须整页跳转：服务端会重定向到飞书授权，完成后再跳回 /me。 */
export const linkFeishu = () => {
  location.href = "/api/me/feishu/link";
};
