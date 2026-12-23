import { useEffect, useRef, useState } from "react";

const TICK = 40;
const WRITING = 1 / 5;
/** 写完后放得更快：剩得越少放得越慢，一直按 1/5 放，最后几个字会往外挤半秒多。 */
const FINISHED = 1 / 2;

/** 已经显示了 shown 个字符，下一步显示到第几个。 */
export function nextShown(text: string, shown: number, writing: boolean): number {
  const next = shown + Math.ceil((text.length - shown) * (writing ? WRITING : FINISHED));
  // 不切开由两个编码单元组成的字符（表情、生僻字）。
  return /[\uDC00-\uDFFF]/.test(text[next] ?? "") ? next + 1 : next;
}

/**
 * 让一批一批到达的文字平缓地显示：每次放出还没显示的一部分，积压越多放得越快，所以不会越落越远，平均只晚约 0.2 秒。
 * 只影响显示，收到的数据不等它。第一次渲染时已有的文字直接全部显示，例如打开一个正在回复的会话。
 */
export function useSteadyText(text: string, writing: boolean): string {
  const [shown, setShown] = useState(text.length);
  const latest = useRef({ text, writing });
  useEffect(() => {
    latest.current = { text, writing };
  }, [text, writing]);

  const behind = shown < text.length;
  useEffect(() => {
    if (!behind) return;
    const timer = setInterval(() => {
      const now = latest.current;
      // 页面在后台时浏览器会把定时器放慢到每秒一次，回来时会看到它还在补。
      const all = document.hidden;
      setShown((n) => (all ? now.text.length : nextShown(now.text, n, now.writing)));
    }, TICK);
    return () => clearInterval(timer);
  }, [behind]);

  return behind ? text.slice(0, shown) : text;
}
