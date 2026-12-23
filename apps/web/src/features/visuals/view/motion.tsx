// 图形里的动画都用 Motion，节奏在这里定。组件只写从什么变成什么，不自己写时长、曲线和 CSS 动画。

import {
  animate,
  AnimatePresence,
  domMin,
  LazyMotion,
  m,
  MotionConfig,
  useMotionValue,
  useReducedMotion,
  type Transition,
} from "motion/react";
import { createContext, use, useEffect, useState, type ReactNode } from "react";

import { blend } from "./blend";

export { m };

const EASE = [0.22, 0.8, 0.24, 1] as const;

/** 没有另外指定时用它：悬停变淡、数值和位置变化。 */
const CHANGE: Transition = { duration: 0.25, ease: EASE };

/** 个别属性另有节奏时用它包一层，例如 `transition={timed({ scaleY: enter(i) })}`；直接写对象，其余属性会用 Motion 自带的时长。 */
export const timed = (parts: Record<string, Transition>): Transition => ({ ...CHANGE, ...parts });

/**
 * 出现时的节奏。i 是一起出现的第几个，依次错开，很多时最后一个也不会等太久；wait 是整组再等几秒。
 * 元素还有别的属性会变时，要用 `timed` 只写给出现的那一个，不然悬停也会跟着等。
 * 之后还会变的属性用 `useEnter`。
 */
export const enter = (i = 0, wait = 0, duration = 0.6): Transition => ({
  duration,
  ease: EASE,
  delay: wait + Math.min(i, 12) * 0.04,
});

/** 和 `enter` 一样，但只管组件第一次画出来的时候，之后的变化用默认的节奏：拖动滑块时，每根条不会再依次等待。 */
export function useEnter(): typeof enter {
  const [entered, setEntered] = useState(false);
  // oxlint-disable-next-line react/set-state-in-effect -- 要等第一批动画开始之后再换
  useEffect(() => setEntered(true), []);
  return entered ? () => CHANGE : enter;
}

/** 把一条线从头画到尾。圆头的线长度为 0 时仍会留下一个点，所以轮到它之前是透明的。 */
export const draw = (i = 0, wait = 0, duration = 0.6) => ({
  initial: { pathLength: 0, opacity: 0 },
  animate: { pathLength: 1, opacity: 1 },
  transition: timed({ pathLength: enter(i, wait, duration), opacity: enter(i, wait, 0.05) }),
});

/** 图表写完之前的灰色轮廓，明暗来回变化。 */
export const pulse = (i = 0) => ({
  initial: { opacity: 0.45 },
  animate: { opacity: 1 },
  transition: { duration: 1.5, repeat: Infinity, repeatType: "mirror", delay: i * 0.12 } as const,
});

/** 指着别的部分时变淡。 */
export const fade = (dim: boolean, to = 0.3) => ({ opacity: dim ? to : 1 });

/** 正在到来：回复还在写，或者刚写完、第一次画出来。翻看旧对话时不是，内容直接显示。 */
const Arriving = createContext(false);

export function Animated({
  fresh,
  writing,
  children,
}: {
  /** 打开时回复正在输出。 */
  fresh: boolean;
  writing: boolean;
  children: ReactNode;
}) {
  const still = useReducedMotion();
  const [opening, setOpening] = useState(fresh);
  // oxlint-disable-next-line react/set-state-in-effect -- 只有第一次画出来的那一批算刚到来，之后出现的是员工操作的结果
  useEffect(() => setOpening(false), []);
  return (
    <LazyMotion features={domMin} strict>
      <MotionConfig transition={CHANGE} skipAnimations={still ?? false}>
        <Arriving value={writing || opening}>{children}</Arriving>
      </MotionConfig>
    </LazyMotion>
  );
}

/** 包住一组会增减的内容，去掉的那一项才有机会播完收起的动画。直接子元素要有 key，并用到 `useAppear`。 */
export const Presence = ({ children }: { children: ReactNode }) => (
  <AnimatePresence initial={use(Arriving)}>{children}</AnimatePresence>
);

const FOLDED = { opacity: 0, height: 0, overflow: "hidden" } as const;
const SHOWN = { opacity: 1, height: "auto", transitionEnd: { overflow: "visible" } } as const;

/**
 * 一项内容怎么出现和消失。正在输出时排在末尾，只需要浮现；员工操作后增减的，要展开和收起高度，下面的内容才不会猛地跳动。
 * margin 是和相邻内容的间距，收起时一并收掉；first 表示间距在下方。
 */
export function useAppear(margin = 0, first = false) {
  const arriving = use(Arriving);
  // 出现之后不再改变，免得写完的那一刻重新播放。
  const [rise] = useState(arriving);
  const side = first ? "marginBottom" : "marginTop";
  const folded = { ...FOLDED, [side]: -margin };
  return {
    initial: rise ? { opacity: 0, y: 4, height: "auto" } : folded,
    animate: { ...SHOWN, y: 0, marginTop: 0, marginBottom: 0 },
    exit: folded,
  };
}

/** 文字里的数字变化时逐步变到新的值，看得出是变多还是变少。用法：`<m.span>{useRolling(text)}</m.span>`。 */
export function useRolling(target: string) {
  const shown = useMotionValue(target);
  const still = useReducedMotion();
  useEffect(() => {
    const from = shown.get();
    if (from === target) return;
    const run = animate(0, 1, {
      ...CHANGE,
      duration: still ? 0 : 0.3,
      onUpdate: (part) => shown.set(part < 1 ? blend(from, target, part) : target),
    });
    return () => run.stop();
  }, [shown, still, target]);
  return shown;
}
