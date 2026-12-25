import { beforeEach, describe, expect, it, vi } from "vitest";

import type { ConversationSummary } from "./types";

const calls: string[] = [];
const api = vi.fn<(path: string, init?: unknown) => Promise<unknown>>();

class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}
vi.mock("@/lib/api", () => ({ api: (p: string, i?: unknown) => api(p, i), ApiError }));
vi.mock("@/app/router", () => ({
  navigate: (to: string) => {
    calls.push(`navigate ${to}`);
    location.pathname = to;
  },
}));
const fetchTimeline = vi.fn<() => Promise<unknown>>();
vi.mock("./history/api", () => ({ fetchTimeline: () => fetchTimeline() }));
vi.mock("@/features/panel", () => ({}));
vi.mock("@/features/visuals", () => ({
  unsentStates: () => [],
  useVisualStates: { getState: () => ({ markSent() {} }) },
}));
vi.mock("@/layout/AppFrame", () => ({}));
vi.mock("@/ui", () => ({}));

vi.stubGlobal("location", { pathname: "/" });
vi.stubGlobal("window", globalThis);

class FakeEventSource extends EventTarget {
  static CLOSED = 2;
  static opened: FakeEventSource[] = [];
  readyState = 1;
  constructor(readonly url: string) {
    super();
    FakeEventSource.opened.push(this);
  }
  close() {
    this.readyState = 2;
  }
  /** 重连时代理返回 502：浏览器关闭连接，不再自己重试。 */
  fail() {
    this.readyState = 2;
    this.dispatchEvent(new Event("error"));
  }
}
vi.stubGlobal("EventSource", FakeEventSource);

const { useChat } = await import("./store");

const conv = (id: string) => ({ id, agentId: "a1", kind: "web" }) as ConversationSummary;
let created = 0;
let failPost = 0;

beforeEach(() => {
  vi.useFakeTimers();
  calls.length = 0;
  created = 0;
  failPost = 0;
  location.pathname = "/";
  useChat.setState({ activeId: null });
  FakeEventSource.opened = [];
  fetchTimeline.mockReset().mockReturnValue(new Promise(() => {}));
  api.mockImplementation(async (path) => {
    calls.push(path);
    if (path === "/api/conversations") return conv(`c${++created}`);
    if (failPost) throw new ApiError(failPost, "发送失败");
    return {};
  });
});

describe("从首页发第一条消息", () => {
  it("消息发成功了才进入会话，不会先看到空会话", async () => {
    await useChat.getState().send("你好", "a1");
    expect(calls).toEqual([
      "/api/conversations",
      "/api/conversations/c1/messages",
      "navigate /c/c1",
    ]);
    expect(useChat.getState().activeId).toBe("c1");
  });

  it("发送失败时留在首页，重试接着用同一个会话", async () => {
    failPost = 500;
    await expect(useChat.getState().send("你好", "a1")).rejects.toThrow("发送失败");
    expect(location.pathname).toBe("/");
    expect(useChat.getState().activeId).toBeNull();

    failPost = 0;
    await useChat.getState().send("你好", "a1");
    expect(created).toBe(1);
    expect(location.pathname).toBe("/c/c1");
  });

  it("没发成功的会话被删掉后，重试时新建一个", async () => {
    failPost = 404;
    await expect(useChat.getState().send("你好", "a1")).rejects.toThrow();
    failPost = 0;
    await useChat.getState().send("你好", "a1");
    expect(created).toBe(2);
    expect(location.pathname).toBe("/c/c2");
  });

  it("等待期间去了别的页面，就不拉回来", async () => {
    const sending = useChat.getState().send("你好", "a1");
    location.pathname = "/tasks";
    await sending;
    expect(location.pathname).toBe("/tasks");
    expect(useChat.getState().activeId).toBeNull();
  });
});

describe("服务重启时", () => {
  const snapshot = {
    items: [],
    open: [],
    runs: {},
    liveOutputsByRun: {},
    liveCursor: 7,
    hasMore: false,
    nextBefore: null,
  };

  it("留在对话页，服务恢复后自动接上", async () => {
    fetchTimeline.mockResolvedValue(snapshot);
    useChat.getState().open("c1", true);
    await vi.advanceTimersByTimeAsync(0);
    expect(FakeEventSource.opened).toHaveLength(1);

    fetchTimeline.mockRejectedValue(new ApiError(502, "请求失败（502）"));
    FakeEventSource.opened[0].fail();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(calls).toEqual([]);
    expect(useChat.getState()).toMatchObject({ activeId: "c1", connected: false });

    fetchTimeline.mockResolvedValue(snapshot);
    await vi.advanceTimersByTimeAsync(5000);
    expect(FakeEventSource.opened).toHaveLength(2);
    expect(useChat.getState().connected).toBe(true);
  });

  it("重连时会话已不存在，才回首页", async () => {
    fetchTimeline.mockResolvedValue(snapshot);
    useChat.getState().open("c1", true);
    await vi.advanceTimersByTimeAsync(0);
    fetchTimeline.mockRejectedValue(new ApiError(404, "Not Found"));
    FakeEventSource.opened[0].fail();
    await vi.advanceTimersByTimeAsync(5000);
    expect(calls).toEqual(["navigate /"]);
  });
});
