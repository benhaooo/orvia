import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { Character, Persona } from "./types";

/**
 * The character library, once per page load. It changes only with a new build; the browser keeps a copy and checks
 * it with the server each time (304 when unchanged), so a deploy shows up on the next reload.
 */
export const usePersonaLibrary = () =>
  useQuery({ queryKey: ["personas"], queryFn: () => api<Character[]>("/api/personas", { cache: "no-cache" }), staleTime: Infinity, gcTime: Infinity });

/** The character and colours a persona names; an unknown one (removed from the library) falls back to the first. */
export function resolve(library: Character[] | undefined, persona: Persona | undefined) {
  if (!library?.length) return null;
  const character = library.find((c) => c.id === persona?.character) ?? library[0];
  const variant = character.variants.find((v) => v.id === persona?.variant) ?? character.variants[0];
  return { character, variant, palette: { ...character.palette, ...variant.palette } };
}

/** Every look the library offers, in order: each character in each colourway. */
export const looks = (library: Character[]): Persona[] => library.flatMap((c) => c.variants.map((v) => ({ character: c.id, variant: v.id })));

/** The order new agents get looks in: every character's first colourway, then every second…, animals before colours. */
function rotation(library: Character[]): Persona[] {
  const most = Math.max(0, ...library.map((c) => c.variants.length));
  return Array.from({ length: most }, (_, i) => library.flatMap((c) => (c.variants[i] ? [{ character: c.id, variant: c.variants[i].id }] : []))).flat();
}

/** The look a new agent gets (the same rule as the server's): the first in rotation no agent wears yet, else the next in turn. */
export function nextLook(library: Character[], used: Persona[]): Persona | null {
  const all = rotation(library);
  if (!all.length) return null;
  return all.find((l) => !used.some((u) => sameLook(u, l))) ?? all[used.length % all.length];
}

export const sameLook = (a: Persona | null | undefined, b: Persona | null | undefined) => !!a && !!b && a.character === b.character && a.variant === b.variant;
