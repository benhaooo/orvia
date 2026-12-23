import { useState, type CSSProperties } from "react";

import { cx } from "@/ui";

import { exchangeModel, type Exchange } from "./exchange";
import { FRAME } from "./frame";
import { textWidth, useWidth } from "./measure";
import { enter, fade, m } from "./motion";
import type { ViewProps } from "./props";

const HEAD = 34;
const LINE = 18;
const FONT = 13;

/** 时序图：几方之间谁先发给谁、发了什么。指着一方时，突出和它有关的消息。 */
export function Sequence({ props }: ViewProps) {
  const [ref, width] = useWidth();
  const [actor, setActor] = useState<number | null>(null);
  const [message, setMessage] = useState<number | null>(null);
  const model = exchangeModel(props);
  if (!model) return null;
  const { actors, messages } = model;
  const column = Math.min(width / actors.length, 240);
  const x = (i: number) => (width - column * actors.length) / 2 + column * (i + 0.5);
  const { rows, bottom } = place(messages, column);

  const involved = (r: { from: number; to: number }, i: number) =>
    actor !== null ? r.from === actor || r.to === actor : message === null || message === i;
  const busy = (i: number) =>
    actor !== null
      ? rows.some((r, k) => involved(r, k) && (r.from === i || r.to === i))
      : message === null || rows[message]?.from === i || rows[message]?.to === i;

  return (
    <div className={FRAME}>
      <div ref={ref} className="relative text-[13px] leading-[18px]" style={{ height: bottom + 4 }}>
        {width > 0 && (
          <>
            {actors.map((name, i) => (
              <m.div key={name} initial={{ opacity: 0 }} animate={fade(!busy(i))}>
                <span
                  className="absolute w-px bg-line-strong"
                  style={{ left: x(i) - 0.5, top: HEAD, bottom: 0 }}
                />
                <div
                  className="absolute top-0 -translate-x-1/2 cursor-default truncate rounded-xl border border-line bg-panel px-3.5 text-[13.5px] leading-8 font-medium shadow-soft"
                  style={{ left: x(i), height: HEAD, maxWidth: column - 8 }}
                  onPointerMove={() => setActor(i)}
                  onPointerLeave={() => setActor(null)}
                >
                  {name}
                </div>
              </m.div>
            ))}
            {rows.map((r, i) => {
              const dim = fade(!involved(r, i), 0.25);
              const box: CSSProperties = r.self
                ? { left: x(r.from), top: r.top, maxWidth: r.span }
                : {
                    left: Math.min(x(r.from), x(r.to)),
                    width: Math.abs(x(r.to) - x(r.from)),
                    top: r.top,
                    height: r.height,
                  };
              return (
                <m.div
                  // oxlint-disable-next-line react/no-array-index-key -- 消息只会在末尾增加，也没有别的标识
                  key={i}
                  className={cx(
                    "absolute text-center",
                    r.self
                      ? "w-max -translate-x-1/2 rounded-lg bg-hover px-2 py-[5px]"
                      : "flex items-end justify-center pb-1.5 text-muted",
                  )}
                  style={box}
                  // 从发出的一方向收到的一方展开。
                  {...(r.self
                    ? { initial: { opacity: 0, scale: 0.95 }, animate: { opacity: 1, scale: 1 } }
                    : { initial: { clipPath: wipe(r.to > r.from) }, animate: { clipPath: OPEN } })}
                  transition={enter(0, 0, 0.45)}
                  onPointerMove={() => setMessage(i)}
                  onPointerLeave={() => setMessage(null)}
                >
                  {/* 底色留着，只把文字和线变淡，不然会透出后面的竖线。 */}
                  <span className={cx(!r.self && "bg-(--surface) px-1")}>
                    <m.span className="text-fg" initial={false} animate={dim}>
                      {r.label}
                    </m.span>
                  </span>
                  {!r.self && (
                    <m.span
                      className="absolute -bottom-[4.5px] left-0"
                      initial={false}
                      animate={dim}
                    >
                      <Arrow
                        width={Math.abs(x(r.to) - x(r.from))}
                        back={r.to < r.from}
                        dashed={r.dashed}
                      />
                    </m.span>
                  )}
                </m.div>
              );
            })}
          </>
        )}
      </div>
    </div>
  );
}

/** 上下多留 8px，箭头和文字才不会被裁掉。 */
const OPEN = "inset(-8px 0% -8px 0%)";
const wipe = (right: boolean) => (right ? "inset(-8px 100% -8px 0%)" : "inset(-8px 0% -8px 100%)");

const Arrow = ({ width, back, dashed }: { width: number; back: boolean; dashed: boolean }) => (
  <svg
    width={width}
    height={9}
    className="block"
    aria-hidden="true"
    fill="none"
    stroke="currentColor"
    strokeWidth={1.4}
    strokeLinecap="round"
    strokeLinejoin="round"
  >
    {/* 翻转写在里层：Safari 不认最外层 svg 上的 transform 属性，箭头会反。 */}
    <g transform={back ? `translate(${width} 0) scale(-1 1)` : undefined}>
      <path d={`M4 4.5H${width - 4}`} strokeDasharray={dashed ? "4 4.5" : undefined} />
      <path d={`M${width - 8.5} 1L${width - 3.5} 4.5L${width - 8.5} 8`} />
    </g>
  </svg>
);

/** 从上到下给每条消息定位置；文字按实际能用的宽度估算行数。 */
function place(messages: Exchange["messages"], column: number) {
  let bottom = HEAD + 14;
  const rows = messages.map((message) => {
    const { from, to, label } = message;
    const self = from === to;
    const span = self ? column - 8 : Math.abs(to - from) * column - 14;
    const lines = Math.max(
      Math.ceil(textWidth(label, FONT) / Math.max(span - (self ? 18 : 8), 50)),
      1,
    );
    const top = bottom;
    const height = lines * LINE + (self ? 10 : 6);
    bottom = top + height + (self ? 14 : 16);
    return { ...message, self, span, top, height };
  });
  return { rows, bottom };
}
