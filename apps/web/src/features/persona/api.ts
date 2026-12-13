import { useQuery } from "@tanstack/react-query";

import { api } from "@/lib/api";

import type { Character, Persona } from "./types";

/**
 * 每次页面加载拉取一次角色库。角色库仅随新版本构建变化；浏览器保留本地缓存并通过 no-cache 与服务端协商
 * （未变更时返回 304），确保新部署后刷新页面即可生效。
 */
export const usePersonaLibrary = () =>
  useQuery({
    queryKey: ["personas"],
    queryFn: () => api<Character[]>("/api/personas", { cache: "no-cache" }),
    staleTime: Infinity,
    gcTime: Infinity,
  });

export function resolve(library: Character[] | undefined, persona: Persona | undefined) {
  if (!library?.length) return null;
  const character = library.find((c) => c.id === persona?.character) ?? library[0];
  const variant =
    character.variants.find((v) => v.id === persona?.variant) ?? character.variants[0];
  return { character, variant, palette: { ...character.palette, ...variant.palette } };
}

export const looks = (library: Character[]): Persona[] =>
  library.flatMap((c) => c.variants.map((v) => ({ character: c.id, variant: v.id })));

/** 新智能体分配形象的轮转顺序：先遍历所有角色的第 1 套配色，再取第 2 套……（优先选不同角色，再选同角色不同配色）。 */
function rotation(library: Character[]): Persona[] {
  const most = Math.max(0, ...library.map((c) => c.variants.length));
  return Array.from({ length: most }, (_, i) =>
    library.flatMap((c) => (c.variants[i] ? [{ character: c.id, variant: c.variants[i].id }] : [])),
  ).flat();
}

/** 为新智能体分配形象（与服务端规则一致）：优先取轮转顺序中尚无人使用的首个形象，全被占用时按已用数量取模顺延。 */
export function nextLook(library: Character[], used: Persona[]): Persona | null {
  const all = rotation(library);
  if (!all.length) return null;
  return all.find((l) => !used.some((u) => sameLook(u, l))) ?? all[used.length % all.length];
}

export const sameLook = (a: Persona | null | undefined, b: Persona | null | undefined) =>
  !!a && !!b && a.character === b.character && a.variant === b.variant;
