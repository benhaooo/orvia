// The pixel characters agents wear. The library comes from the server (GET /api/personas, built from
// apps/server/internal/persona/characters/*.json); an agent's persona names one character and one colourway.

/** A point on the character's grid: [column, row]. */
export type Pt = [number, number];

/** Pixels as rows of palette keys ('.' is see-through), the top-left one at `at`. */
export interface Sprite {
  at: Pt;
  rows: string[];
}

export interface Character {
  id: string;
  name: string;
  order: number;
  palette: Record<string, string>;
  /** Colourways: palette keys they change. The first is the default. */
  variants: { id: string; name: string; palette: Record<string, string> }[];
  /** Which palette keys the rig paints with when it draws eyes, a mouth, raised arms and paws on props. */
  roles: { fur: string; eye: string; mouth: string; paw: string; blush: string };
  /** body, loaf (squashed: asleep, landing), legs, ears.normal|perk|flat|flick, tail.a|b|up|down|wrap. */
  sprites: Record<string, Sprite>;
  /** Where the rig puts what it draws, on the standing pose (the loaf pose moves the face down by loafShift). */
  anchors: {
    /** The top pixel of each eye. */
    eyes: [Pt, Pt];
    /** Where an asleep character blows a bubble from; none, no bubble. */
    nose?: Pt;
    mouth: Pt;
    blush: [Pt, Pt];
    /** Shoulders, where a raised arm starts. */
    armL: Pt;
    armR: Pt;
    /** The top middle of things held in front (a document, a laptop). */
    hold: Pt;
    /** Above the head on the right, where bubbles, the clock and the question mark go. */
    fx: Pt;
    sweat: Pt;
    /** First column, row and last column of the shadow. */
    shadow: [number, number, number];
    sparkles: Pt[];
  };
  loafShift: number;
  /** Where the grid's origin sits on the canvas, and two views of it: everything, and a square around the character. */
  frame: { origin: Pt; full: [number, number, number, number]; avatar: [number, number, number, number] };
}

/** The look an agent wears. */
export interface Persona {
  character: string;
  variant: string;
}

/** What the avatar is doing. */
export type AvatarState = "idle" | "sleep" | "think" | "search" | "read" | "compute" | "send" | "sched" | "write" | "ask" | "happy" | "error";

/** Small things an idle avatar does now and then. */
export type Fidget = "blink" | "left" | "right" | "ear" | "swish" | "yawn";
