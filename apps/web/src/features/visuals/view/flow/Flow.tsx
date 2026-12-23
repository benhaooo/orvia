import { useMemo, useState } from "react";

import { cx } from "@/ui";

import { FRAME } from "../frame";
import { useWidth } from "../measure";
import { draw, enter, fade, m, timed } from "../motion";
import type { Props, ViewProps } from "../props";
import { CHIP, fit, queue } from "./layout";
import { flowModel, type Tone } from "./model";

const TONE: Record<Tone, string> = {
  info: "border-accent/35 bg-accent-soft",
  success: "border-ok/35 bg-[color-mix(in_srgb,var(--ok)_9%,var(--panel))]",
  warning: "border-warn/35 bg-[color-mix(in_srgb,var(--warn)_9%,var(--panel))]",
  danger: "border-bad/35 bg-[color-mix(in_srgb,var(--bad)_9%,var(--panel))]",
};
/** 写完时节点先移到各自的位置，再画连线。单位是秒。 */
const SETTLE = 0.25;

/** 略微宽一点时整体缩小，字还看得清；再宽就左右滑动。 */
const SMALLEST = 0.72;

/** 流程图、关系图、层级图：只需要给出节点和连线，位置自动算。指着一个节点时，突出和它直接相连的部分。 */
export function Flow({ props }: ViewProps) {
  const [ref, width] = useWidth();
  const [active, setActive] = useState<string | null>(null);
  // 每次操作都会得到新的属性对象，内容没变时不用重新排布局。
  const source = JSON.stringify(props);
  const drawn = useMemo(() => {
    const current = JSON.parse(source) as Props;
    const model = flowModel(current);
    if (!model || width === 0) return null;
    return current.unfinished ? queue(model, width) : fit(model, width);
  }, [source, width]);
  const scale = drawn ? Math.min(1, width / drawn.width) : 1;
  const zoom = scale < SMALLEST ? 1 : scale;
  const edges = drawn?.edges ?? [];
  const on = (e: { from: string; to: string }) =>
    active === null || e.from === active || e.to === active;
  const near = new Set(
    active === null
      ? []
      : [active, ...edges.flatMap(({ edge: e }) => (on(e) ? [e.from, e.to] : []))],
  );
  return (
    <div className={FRAME}>
      {/* 放得下就不滚动：节点归位途中会短暂超出边界，滚动条会闪一下。 */}
      <div ref={ref} className={cx(scale < SMALLEST && "overflow-x-auto")}>
        {drawn && (
          <div
            className="relative mx-auto text-[13.5px] leading-[19px]"
            style={{ width: drawn.width, height: drawn.height, zoom }}
          >
            <svg
              width={drawn.width}
              height={drawn.height}
              className="absolute inset-0 overflow-visible"
              aria-hidden="true"
              fill="none"
              strokeWidth={1.5}
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              {edges.map(({ edge, path, end }, i) => (
                <m.g
                  key={`${edge.from}→${edge.to}:${path}`}
                  className={active !== null && on(edge) ? "stroke-fg" : "stroke-faint"}
                  initial={false}
                  animate={fade(!on(edge), 0.25)}
                >
                  {edge.dashed ? (
                    <m.path
                      d={path}
                      strokeDasharray="4 4.5"
                      initial={{ opacity: 0 }}
                      animate={{ opacity: 1 }}
                      transition={enter(i, SETTLE)}
                    />
                  ) : (
                    <m.path d={path} {...draw(i, SETTLE)} />
                  )}
                  {edge.arrow && (
                    // 画法里有 transform 属性，动画也会写 transform，所以分两层。
                    <g transform={`translate(${end.x} ${end.y}) rotate(${end.angle})`}>
                      <m.path
                        d="M-5.5 -3.5L0 0L-5.5 3.5"
                        initial={{ opacity: 0 }}
                        animate={{ opacity: 1 }}
                        transition={enter(i, SETTLE + 0.3, 0.2)}
                      />
                    </g>
                  )}
                </m.g>
              ))}
            </svg>
            {drawn.nodes.map(({ node, rows, pad, x, y, width: w, height }) => (
              <m.div
                key={node.id}
                className={cx(
                  "absolute flex cursor-default flex-col items-center justify-center border text-center text-balance break-words shadow-soft",
                  node.decision ? "rounded-full" : "rounded-xl",
                  node.tone
                    ? TONE[node.tone]
                    : cx("bg-panel", node.decision ? "border-line-strong" : "border-line"),
                )}
                // 边框和估算误差从内边距里让出来，免得最后一个字折行。
                style={{ paddingInline: pad - 4 }}
                // 写完时从依次排开移到各自的位置，只移动这一次。
                initial={{ opacity: 0, scale: 0.95, left: x, top: y, width: w, height }}
                animate={{
                  ...fade(active !== null && !near.has(node.id)),
                  scale: 1,
                  left: x,
                  top: y,
                  width: w,
                  height,
                }}
                onPointerMove={() => setActive(node.id)}
                onPointerLeave={() => setActive(null)}
              >
                <span className="font-medium">{node.label}</span>
                {node.note && (
                  <span className="text-[12px] leading-[17px] text-muted">{node.note}</span>
                )}
                {rows.map((row) => (
                  <span
                    key={row.join()}
                    className="flex text-[12px] whitespace-nowrap"
                    style={{ gap: CHIP.gap, marginTop: CHIP.gap }}
                  >
                    {row.map((item) => (
                      <span
                        key={item}
                        className="flex items-center rounded-md bg-fg/6"
                        style={{ height: CHIP.height, paddingInline: CHIP.pad }}
                      >
                        {item}
                      </span>
                    ))}
                  </span>
                ))}
              </m.div>
            ))}
            {edges.map(
              ({ edge, path, label }, i) =>
                label && (
                  <m.span
                    key={`${edge.from}→${edge.to}:${path}`}
                    className={cx(
                      "absolute -translate-1/2 border border-line bg-panel px-1.5 text-center text-[12px] leading-[17px] text-balance text-muted",
                      label.height > 20 ? "rounded-lg" : "rounded-full whitespace-nowrap",
                    )}
                    style={{
                      left: label.x,
                      top: label.y,
                      width: "max-content",
                      maxWidth: label.width,
                    }}
                    initial={{ scale: 0 }}
                    animate={{ ...fade(!on(edge), 0.25), scale: 1 }}
                    transition={timed({ scale: enter(i, SETTLE, 0.35) })}
                  >
                    {edge.label}
                  </m.span>
                ),
            )}
          </div>
        )}
      </div>
    </div>
  );
}
