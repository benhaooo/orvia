import { useCallback, useLayoutEffect, useRef, useState, type UIEvent } from "react";

const NEAR_BOTTOM = 80;

export interface ScrollPosition {
  top: number;
  height: number;
  client: number;
}

/**
 * 一次滚动事件之后是否继续贴底。只有向上滚才取消贴底：程序滚到底之后、滚动事件触发之前，
 * 内容可能又变高了（例如刚发的消息和回复先后到达），只看离底距离会误判为员工离开了底部。
 */
export function nextStick(stick: boolean, prevTop: number, p: ScrollPosition): boolean {
  if (p.height - p.top - p.client < NEAR_BOTTOM) return true;
  if (p.top < prevTop) return false;
  return stick;
}

/** 停在底部时，内容变高（新消息、流式输出、图片加载）、列表变矮（窗口变小）或输入框变高，就跟着滚到底。 */
export function useFollowBottom() {
  const scroller = useRef<HTMLDivElement | null>(null);
  const stick = useRef(true);
  const lastTop = useRef(0);
  const anchor = useRef<{ node: Element; top: number } | null>(null);
  const [away, setAway] = useState(false);

  const follow = useCallback(() => {
    const el = scroller.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, []);

  const observe = useCallback(
    (el: HTMLDivElement | null) => {
      if (!el) return;
      const ro = new ResizeObserver(follow);
      ro.observe(el);
      return () => ro.disconnect();
    },
    [follow],
  );

  const scrollerRef = useCallback(
    (el: HTMLDivElement | null) => {
      scroller.current = el;
      const cleanup = observe(el);
      return () => {
        cleanup?.();
        scroller.current = null;
      };
    },
    [observe],
  );

  /**
   * 浮在列表上方、贴着底边的输入区。列表用 `--dock`（输入区高度）在末尾留白，最后一条消息才不会被盖住。
   * 要放在列表之后渲染：挂上时读列表的滚动条宽度，让输入区和消息对齐，也不盖住滚动条。
   */
  const dockRef = useCallback(
    (dock: HTMLDivElement | null) => {
      const el = scroller.current;
      if (!dock || !el) return;
      dock.style.right = `${el.offsetWidth - el.clientWidth}px`;
      const ro = new ResizeObserver(() => {
        el.style.setProperty("--dock", `${dock.offsetHeight}px`);
        follow();
      });
      ro.observe(dock);
      return () => ro.disconnect();
    },
    [follow],
  );

  const onScroll = useCallback((e: UIEvent<HTMLDivElement>) => {
    const el = e.currentTarget;
    const p = { top: el.scrollTop, height: el.scrollHeight, client: el.clientHeight };
    stick.current = nextStick(stick.current, lastTop.current, p);
    lastTop.current = p.top;
    setAway(!stick.current);
  }, []);

  /** 员工自己发消息：不管之前翻到哪里，都回到底部并重新贴底。 */
  const toBottom = useCallback(() => {
    stick.current = true;
    setAway(false);
    follow();
  }, [follow]);

  /** 「回到底部」按钮：平滑滚到底并重新贴底。滚动途中 scrollTop 只增不减，nextStick 会保持贴底。 */
  const jump = useCallback(() => {
    const el = scroller.current;
    if (!el) return;
    stick.current = true;
    setAway(false);
    el.scrollTo({ top: el.scrollHeight, behavior: "smooth" });
  }, []);

  /** 在列表顶部插入更早的消息前调用：记住首个可见消息的位置，插入后保持它不动。 */
  const keepPosition = useCallback(() => {
    const el = scroller.current;
    if (!el) return;
    const top = el.getBoundingClientRect().top;
    const node = Array.from(el.querySelectorAll("[data-message-block]")).find(
      (b) => b.getBoundingClientRect().bottom >= top,
    );
    if (node) {
      stick.current = false;
      anchor.current = { node, top: node.getBoundingClientRect().top };
    }
  }, []);

  useLayoutEffect(() => {
    const saved = anchor.current;
    if (saved && scroller.current && saved.node.isConnected)
      scroller.current.scrollTop += saved.node.getBoundingClientRect().top - saved.top;
    anchor.current = null;
  });

  return {
    scrollerRef,
    contentRef: observe,
    dockRef,
    onScroll,
    toBottom,
    jump,
    keepPosition,
    away,
  };
}
