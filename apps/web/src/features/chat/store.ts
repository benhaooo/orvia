import { create } from "zustand";

import { navigate } from "@/app/router";
import type { Me } from "@/features/auth";
import { fileTab, usePanel } from "@/features/panel";
import { unsentStates, useVisualStates } from "@/features/visuals";
import { asideFits } from "@/layout/AppFrame";
import { api, ApiError } from "@/lib/api";
import { queryClient } from "@/lib/query";
import { reconnectDelay } from "@/lib/retry";
import { toast } from "@/ui";

import { fetchTimeline } from "./history/api";
import { chatKeys } from "./keys";
import { apply, emptyTimeline, fromSnapshot, prependSnapshot, type Timeline } from "./timeline";
import type { ConversationSummary, DeliveredFile, Push } from "./types";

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
  decide: (confirmationId: string, decision: "confirmed" | "cancelled") => Promise<void>;
}

let source: EventSource | null = null;
let generation = 0;
let retryTimer: number | undefined;
let listTimer: number | undefined;
/** 已建好、但第一条消息没发成功的会话；重试时接着用，不多留一个空会话。 */
let draft: ConversationSummary | null = null;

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
    function retry() {
      set({ connected: false });
      retryTimer = window.setTimeout(() => void connect(), reconnectDelay());
    }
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
        retry();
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
        `/api/conversations/${conversationId}/stream?after=${snapshot.cursor}`,
      );
      source = es;
      es.addEventListener("message", (m: MessageEvent<string>) => {
        if (source !== es) return;
        const push = JSON.parse(m.data) as Push;
        set((s) => ({ timeline: apply(s.timeline, push), connected: true }));
        const item = push.type === "put" ? push.data.item : null;
        const ended = push.type === "run" && !!push.data.end;
        if (ended || item?.kind === "user" || push.type === "title") scheduleListRefresh();
        if (ended || item?.kind === "files")
          void queryClient.invalidateQueries({ queryKey: chatKeys.files(conversationId) });
        if (item?.kind === "files" && get().ready) showDelivered(item.files);
      });
      es.addEventListener("resync", () => {
        if (source !== es) return;
        get().open(conversationId, true);
      });
      es.addEventListener("ready", () => source === es && set({ ready: true, connected: true }));
      es.addEventListener("error", () => {
        if (source !== es) return;
        set({ connected: false });
        // 服务重启时代理返回 502，浏览器就不再自己重连。重新读取快照：会话已不存在或无权访问时，由 connect 回首页。
        if (es.readyState === EventSource.CLOSED) {
          source = null;
          retry();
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
    const { activeId } = get();
    if (activeId) return post(activeId, text, files);

    const from = location.pathname;
    const conv =
      draft && draft.agentId === agentId
        ? draft
        : await api<ConversationSummary>("/api/conversations", { body: { agentId } });
    draft = conv;
    // 发成功了再跳过去：先跳的话会看到一个空会话，发送失败时写好的内容也跟着首页一起没了。
    try {
      await post(conv.id, text, files);
    } catch (e) {
      // 这个会话已经在侧栏里被删掉了，下次重试要新建。
      if (e instanceof ApiError && e.status === 404) draft = null;
      throw e;
    }
    draft = null;
    queryClient.setQueryData<ConversationSummary[]>(chatKeys.conversations, (list) => [
      { ...conv, running: true },
      ...(list ?? []).filter((c) => c.id !== conv.id),
    ]);
    scheduleListRefresh();
    // 等待期间员工可能已经去了别的页面，不把人拉回来。
    if (location.pathname !== from) return;
    navigate(`/c/${conv.id}`);
    get().open(conv.id);
  },

  async stop() {
    await api(`/api/conversations/${get().activeId}/stop`, { body: {} });
  },

  async decide(confirmationId, decision) {
    await api(`/api/confirmations/${confirmationId}`, { body: { decision } });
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

async function post(conversationId: string, text: string, files: File[]) {
  const ids = await Promise.all(files.map(async (f) => (await upload(conversationId, f)).id));
  const states = unsentStates(conversationId);
  await api(`/api/conversations/${conversationId}/messages`, {
    body: { text, files: ids, ui: states.map((s) => ({ values: s.state, shown: s.shown })) },
  });
  useVisualStates.getState().markSent(states);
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
  if (!res.ok) throw new ApiError(res.status, body.message ?? `上传「${file.name}」失败`);
  return body;
}
