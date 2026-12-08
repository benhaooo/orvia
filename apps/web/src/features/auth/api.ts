import { useMutation, useQuery } from "@tanstack/react-query";
import { api, ApiError } from "@/lib/api";
import type { Me, SignInMethods } from "./types";

export const meKey = ["me"] as const;
const methodsKey = ["auth", "methods"] as const;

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

export const useSignInMethods = () => useQuery({ queryKey: methodsKey, queryFn: () => api<SignInMethods>("/api/auth/methods"), staleTime: Infinity });

export interface SetupInput {
  code: string;
  company: string;
  name: string;
  email: string;
  password: string;
}

export const useSetup = () => useMutation({ mutationFn: (body: SetupInput) => api("/api/auth/setup", { body }) });

export const usePasswordLogin = () => useMutation({ mutationFn: (body: { email: string; password: string }) => api("/api/auth/login", { body }) });

export const useChangePassword = () => useMutation({ mutationFn: (body: { current: string; password: string }) => api("/api/auth/password", { body }) });
