// Data of the 全景 view (GET /api/admin/atlas) and the activity it plays.

export interface AtlasData {
  days: number;
  agents: { id: string; name: string; tools: number }[];
  totals: { runs: number; users: number; tokens: number; members: number; toolCalls: number };
  entries: { id: string; label: string; icon: string; runs: number }[];
  resources: {
    id: string;
    label: string;
    description: string;
    icon: string;
    tools: string[];
    identity?: string;
    connected: boolean;
    calls: number;
    errors: number;
    toolStats: { name: string; label: string; enabled: boolean; calls: number; errors: number }[];
  }[];
  people: { id: string; name: string; avatarUrl: string | null; runs: number }[];
  flows: { userId: string | null; entry: string; runs: number }[];
  names: Record<string, string>;
  toolLabels: Record<string, string>;
  replay: {
    runs: { id: string; userId: string | null; entry: string; status: string; at: string; finishedAt: string | null }[];
    tools: { runId: string; tool: string; ok: boolean; at: string; ms: number | null }[];
  };
}

/** One thing that happened: a run started, a tool was called, a run ended. Live, replayed or simulated. */
export type Act =
  | { type: "run"; runId: string; userId: string | null; userName?: string; entry: string }
  | { type: "tool"; runId: string; userId: string | null; tool: string; ok: boolean }
  | { type: "done"; runId: string; userId: string | null; status: string };

/** A line in the activity feed. */
export interface Tick {
  key: number;
  at: Date;
  who: string;
  what: string;
  tone: Tone;
}

export type Mode = "live" | "replay" | "demo";

/** What a pulse means; each has its own colour (see theme.ts). */
export type Tone = "request" | "call" | "reply" | "error";
