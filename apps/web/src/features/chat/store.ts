import { create } from "zustand";

import { navigate } from "@/app/router";
import type { Me } from "@/features/auth";
import { fileTab, usePanel } from "@/features/panel";
import { unsentStates, useVisualStates } from "@/features/visuals";
import { asideFits } from "@/layout/AppFrame";
import { api, ApiError } from "@/lib/api";
import { queryClient } from "@/lib/query";
import { toast } from "@/ui";

import { fetchTimeline } from "./history/api";
import { chatKeys } from "./keys";
import {
  apply,
  emptyTimeline,
  fromSnapshot,
  prependSnapshot,
  myOpenRuns,
  type Timeline,
} from "./timeline";
import type { ConversationSummary, DeliveredFile, UiEvent } from "./types";

const AGENT_KEY = "orvia.agent";

interface ChatState {
  me: Me | null;
  agentId: string | null;
  activeId: string | null;
  timeline: Timeline;
  hasMore: boolean;
  nextBefore: string | null;
  loadingMore: boolean;
  loadMore: (beforePrepend?: () => void) => Promise<void>;
  ready: boolean;
  connected: boolean;

  init: (me: Me) => void;
  pickAgent: (id: string) => void;
  open: (id: string | null, refresh?: boolean) => void;
  send: (text: string, agentId?: string, files?: File[]) => Promise<void>;
  stop: () => Promise<void>;
  decide: (actionId: string, decision: "confirmed" | "cancelled") => Promise<void>;
}

let source: EventSource | null = null;
let generation = 0;
let retryTimer: number | undefined;
let listTimer: number | undefined;

export const useChat = create<ChatState>((set, get) => ({
  me: null,
  agentId: null,
  activeId: null,
  timeline: emptyTimeline(),
  hasMore: false,
  nextBefore: null,
  loadingMore: false,
  ready: true,
  connected: true,

  init(me) {
    let saved: string | null = null;
    try {
      saved = localStorage.getItem(AGENT_KEY);
    } catch {
      /* 读取受限时回退为空 */
    }
    set({ me, agentId: saved });
  },

  pickAgent(id) {
    set({ agentId: id });
    try {
      localStorage.setItem(AGENT_KEY, id);
    } catch {
      /* 写入受限时静默忽略 */
    }
  },

  open(id, refresh = false) {
    if (get().activeId === id && !refresh) return;
    const version = ++generation;
    clearTimeout(retryTimer);
    source?.close();
    source = null;
    set({
      activeId: id,
      timeline: emptyTimeline(),
      ready: id === null,
      connected: true,
      hasMore: false,
      nextBefore: null,
      loadingMore: false,
    });
    if (!id) return;
    const conversationId = id;
    async function connect() {
      let snapshot;
      try {
        snapshot = await fetchTimeline(conversationId);
      } catch (error) {
        if (version !== generation) return;
        if (error instanceof ApiError && [401, 403, 404].includes(error.status)) {
          navigate("/", { replace: true });
          return;
        }
        set({ connected: false });
        retryTimer = window.setTimeout(() => void connect(), 3000);
        return;
      }
      if (version !== generation) return;
      set({
        timeline: fromSnapshot(snapshot),
        ready: true,
        connected: true,
        hasMore: snapshot.hasMore,
        nextBefore: snapshot.nextBefore,
      });
      const es = new EventSource(
        `/api/conversations/${conversationId}/stream?after=${snapshot.liveCursor}`,
      );
      source = es;
      es.addEventListener("message", (m: MessageEvent<string>) => {
        if (source !== es) return;
        const ev = JSON.parse(m.data) as UiEvent;
        set((s) => ({ timeline: apply(s.timeline, ev), connected: true }));
        if (ev.type === "run_end" || ev.type === "user" || ev.type === "title")
          scheduleListRefresh();
        if (ev.type === "run_end" || ev.type === "files")
          void queryClient.invalidateQueries({ queryKey: chatKeys.files(conversationId) });
        if (ev.type === "files" && get().ready) showDelivered(ev.data.files ?? []);
      });
      es.addEventListener("resync", () => {
        if (source !== es) return;
        get().open(conversationId, true);
      });
      es.addEventListener("ready", () => source === es && set({ ready: true, connected: true }));
      es.addEventListener("error", () => {
        if (source !== es) return;
        set({ connected: false });
        if (es.readyState === EventSource.CLOSED) {
          source = null;
          navigate("/", { replace: true });
        }
      });
    }
    void connect();
  },

  async loadMore(beforePrepend) {
    const { activeId, nextBefore, loadingMore } = get();
    if (!activeId || !nextBefore || loadingMore) return;
    const version = generation;
    set({ loadingMore: true });
    try {
      const older = await fetchTimeline(activeId, nextBefore);
      if (version !== generation) return;
      beforePrepend?.();
      set((s) => ({
        timeline: prependSnapshot(s.timeline, older),
        hasMore: older.hasMore,
        nextBefore: older.nextBefore,
      }));
    } catch {
      if (version === generation) toast("更早的消息加载失败，请再试一次", "error");
    } finally {
      if (version === generation) set({ loadingMore: false });
    }
  },

  async send(text, agentId, files = []) {
    let id = get().activeId;
    if (!id) {
      const conv = await api<ConversationSummary>("/api/conversations", {
        body: { agentId },
      });
      queryClient.setQueryData<ConversationSummary[]>(chatKeys.conversations, (list) => [
        conv,
        ...(list ?? []),
      ]);
      navigate(`/c/${conv.id}`);
      get().open(conv.id);
      id = conv.id;
    }
    const conversationId = id;
    const ids = await Promise.all(files.map(async (f) => (await upload(conversationId, f)).id));
    const states = unsentStates(id);
    await api(`/api/conversations/${id}/messages`, {
      body: { text, files: ids, ui: states.map((s) => ({ values: s.state, shown: s.shown })) },
    });
    useVisualStates.getState().markSent(states);
  },

  async stop() {
    const runs = myOpenRuns(get().timeline, get().me?.id);
    await Promise.all(runs.map((runId) => api(`/api/runs/${runId}/abort`, { body: {} })));
  },

  async decide(actionId, decision) {
    await api(`/api/actions/${actionId}`, { body: { decision } });
  },
}));

function showDelivered(files: DeliveredFile[]) {
  // 面板会盖住聊天时不自动打开，回复还没看就被挡住了；员工点文件卡片时再打开。
  if (!asideFits()) return;
  usePanel.getState().showAll(files.filter((f) => f.preview !== "none").map((f) => fileTab(f)));
}

function scheduleListRefresh() {
  clearTimeout(listTimer);
  listTimer = window.setTimeout(
    () => void queryClient.invalidateQueries({ queryKey: chatKeys.conversations }),
    400,
  );
}

async function upload(
  conversationId: string,
  file: File,
): Promise<{ id: string; name: string; size: number }> {
  const form = new FormData();
  form.append("file", file, file.name);
  const res = await fetch(`/api/conversations/${conversationId}/uploads`, {
    method: "POST",
    body: form,
  });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.message ?? `上传「${file.name}」失败`);
  return body;
}
