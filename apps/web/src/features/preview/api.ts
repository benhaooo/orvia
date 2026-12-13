import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { api } from "@/lib/api";

import type { PreviewState, SheetData } from "./types";

export const fileUrl = (id: string) => `/api/files/${id}`;
export const previewContentUrl = (id: string) => `/api/files/${id}/preview/content`;

const PENDING_LIMIT = 5 * 60_000;

/** 预览还在生成时每 2 秒问一次，最多等 5 分钟；超过后 late 为 true，不再轮询。 */
export function usePreviewState(id: string) {
  const [lateId, setLateId] = useState<string | null>(null);
  const late = lateId === id;
  useEffect(() => {
    const t = setTimeout(() => setLateId(id), PENDING_LIMIT);
    return () => clearTimeout(t);
  }, [id]);
  const query = useQuery({
    queryKey: ["file-preview", id],
    queryFn: () => api<PreviewState>(`/api/files/${id}/preview`),
    staleTime: Infinity,
    retry: false,
    refetchInterval: (q) => (q.state.data?.status === "pending" && !late ? 2000 : false),
  });
  return { ...query, late };
}

export const useSheetData = (id: string) =>
  useQuery({
    queryKey: ["file-preview-sheet", id],
    queryFn: () => api<SheetData>(previewContentUrl(id)),
    staleTime: Infinity,
    retry: false,
  });

const TEXT_LIMIT = 200_000;

export const usePreviewText = (id: string) =>
  useQuery({
    queryKey: ["file-preview-text", id],
    queryFn: async () => {
      const res = await fetch(previewContentUrl(id), { credentials: "same-origin" });
      if (!res.ok) throw new Error("读取失败");
      const text = await res.text();
      return text.length > TEXT_LIMIT ? text.slice(0, TEXT_LIMIT) + "\n…" : text;
    },
    staleTime: Infinity,
    retry: false,
  });
