import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/lib/api";

import { adminKeys } from "../api";
import type { ModelCatalog, ModelInput, ServiceInput, TestInput, TestResult } from "./types";

export const useModels = () =>
  useQuery({ queryKey: adminKeys.models, queryFn: () => api<ModelCatalog>("/api/admin/models") });

function useRefresh() {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: adminKeys.models });
}

export function useSaveService() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ id, ...body }: ServiceInput & { id?: string }) =>
      id
        ? api<{ ok: boolean }>(`/api/admin/model-services/${id}`, { method: "PUT", body }).then(
            () => ({ id }),
          )
        : api<{ id: string }>("/api/admin/model-services", { body }),
    onSuccess: refresh,
  });
}

export function useDeleteService() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (id: string) => api(`/api/admin/model-services/${id}`, { method: "DELETE" }),
    onSuccess: refresh,
  });
}

export const useTestService = () =>
  useMutation({
    mutationFn: (body: TestInput) => api<TestResult>("/api/admin/model-services/test", { body }),
  });

export function useSaveModel() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ id, serviceId, ...body }: ModelInput & { id?: string; serviceId: string }) =>
      id
        ? api(`/api/admin/models/${id}`, { method: "PUT", body })
        : api(`/api/admin/model-services/${serviceId}/models`, { body }),
    onSuccess: refresh,
  });
}

export function useDeleteModel() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (id: string) => api(`/api/admin/models/${id}`, { method: "DELETE" }),
    onSuccess: refresh,
  });
}

export function useSetDefaultModel() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (id: string) => api(`/api/admin/models/${id}/default`, { method: "PUT", body: {} }),
    onSuccess: refresh,
  });
}
