import { create } from "zustand";
import { navigate } from "@/app/router";
import type { Me } from "@/features/auth";
import { api } from "@/lib/api";
import { queryClient } from "@/lib/query";
import { chatKeys } from "./keys";
import { apply, emptyTimeline, myOpenRuns, type Timeline } from "./timeline";
import type { ConversationSummary, UiEvent } from "./types";

const AGENT_KEY = "orvia.agent";

/**
 * The chat side's interface state: who is signed in, the agent picked in the rail, and the open conversation with
 * its live event stream. Lists from the server (agents, conversations) are queries, see api.ts.
 */
interface ChatState {
  me: Me | null;
  /** The agent picked in the rail, as remembered; useCurrentAgent falls back to the first agent. */
  agentId: string | null;
  activeId: string | null;
  timeline: Timeline;
  /** The stream has delivered its replay. */
  ready: boolean;
  connected: boolean;

  init(me: Me): void;
  pickAgent(id: string): void;
  open(id: string | null): void;
  /** Send from the home screen (creates the conversation) or into the open one. */
  send(text: string, agentId?: string, files?: File[]): Promise<void>;
  stop(): Promise<void>;
  decide(actionId: string, decision: "confirmed" | "cancelled"): Promise<void>;
}

let source: EventSource | null = null;
let listTimer: number | undefined;

export const useChat = create<ChatState>((set, get) => ({
  me: null,
  agentId: null,
  activeId: null,
  timeline: emptyTimeline(),
  ready: true,
  connected: true,

  init(me) {
    let saved: string | null = null;
    try {
      saved = localStorage.getItem(AGENT_KEY);
    } catch {
      /* none */
    }
    set({ me, agentId: saved });
  },

  pickAgent(id) {
    set({ agentId: id });
    try {
      localStorage.setItem(AGENT_KEY, id);
    } catch {
      /* not remembered */
    }
  },

  open(id) {
    if (get().activeId === id && (id === null || source)) return;
    source?.close();
    source = null;
    set({ activeId: id, timeline: emptyTimeline(), ready: id === null, connected: true });
    if (!id) return;

    // EventSource reconnects by itself and sends Last-Event-ID, so the server resumes where we left off.
    const es = new EventSource(`/api/conversations/${id}/stream`);
    source = es;
    es.onmessage = (m) => {
      if (source !== es) return;
      const ev = JSON.parse(m.data) as UiEvent;
      set((s) => ({ timeline: apply(s.timeline, ev), connected: true }));
      if (ev.type === "run_end" || ev.type === "user") scheduleListRefresh();
      if (ev.type === "run_end" || ev.type === "files") void queryClient.invalidateQueries({ queryKey: chatKeys.files(id) });
    };
    es.addEventListener("ready", () => source === es && set({ ready: true, connected: true }));
    es.onerror = () => {
      if (source !== es) return;
      set({ connected: false });
      if (es.readyState === EventSource.CLOSED) {
        // 404 etc.: the conversation is gone.
        source = null;
        navigate("/", { replace: true });
      }
    };
  },

  async send(text, agentId, files = []) {
    let id = get().activeId;
    if (!id) {
      const conv = await api<ConversationSummary>("/api/conversations", { body: { agentId: agentId ?? get().agentId ?? undefined } });
      queryClient.setQueryData<ConversationSummary[]>(chatKeys.conversations, (list) => [conv, ...(list ?? [])]);
      navigate(`/c/${conv.id}`);
      get().open(conv.id);
      id = conv.id;
    }
    const ids: string[] = [];
    for (const f of files) ids.push((await upload(id, f)).id);
    await api(`/api/conversations/${id}/messages`, { body: { text, files: ids } });
  },

  async stop() {
    // The reply going on and the messages waiting after it.
    const runs = myOpenRuns(get().timeline, get().me?.id);
    await Promise.all(runs.map((runId) => api(`/api/runs/${runId}/abort`, { body: {} })));
  },

  async decide(actionId, decision) {
    await api(`/api/actions/${actionId}`, { body: { decision } });
  },
}));

/** Titles and running dots in the sidebar come from the server; refresh soon after things change. */
function scheduleListRefresh() {
  clearTimeout(listTimer);
  listTimer = window.setTimeout(() => void queryClient.invalidateQueries({ queryKey: chatKeys.conversations }), 400);
}

/** Sends a file to the conversation's file library; the next message carries it to the agent. */
async function upload(conversationId: string, file: File): Promise<{ id: string; name: string; size: number }> {
  const form = new FormData();
  form.append("file", file, file.name);
  const res = await fetch(`/api/conversations/${conversationId}/uploads`, { method: "POST", body: form });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.message ?? `上传「${file.name}」失败`);
  return body;
}
