// Who is signed in.

import { useQuery } from "@tanstack/react-query";
import { api, ApiError } from "@/lib/api";
import type { Me } from "./types";

export const meKey = ["me"] as const;

/** The signed-in user, or null when nobody is (the server answers 401). */
export const useMe = () =>
  useQuery({
    queryKey: meKey,
    queryFn: () =>
      api<Me>("/api/auth/me").catch((e) => {
        if (e instanceof ApiError && e.status === 401) return null;
        throw e;
      }),
    staleTime: Infinity,
  });
