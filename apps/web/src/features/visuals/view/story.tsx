// 用来把内容说清楚的标签：关键数字、提示框、步骤、时间线。

import type { ReactNode } from "react";

import { cx } from "@/ui";
import { Alert, ArrowDown, ArrowUp, Check, Info, Success } from "@/ui/icons";

import { enter, m, Presence, useAppear, useRolling } from "./motion";
import { pick, text, type ViewProps } from "./props";

const TONE_TEXT: Record<string, string> = {
  info: "text-accent",
  success: "text-ok",
  warning: "text-warn",
  danger: "text-bad",
};

const CHANGE: Record<string, string> = {
  info: "bg-accent-soft text-accent",
  success: "bg-ok/10 text-ok",
  warning: "bg-warn/10 text-warn",
  danger: "bg-bad/10 text-bad",
};

/** 一个最重要的数字。change 以正负号开头时带箭头；涨跌是好是坏由 tone 决定，不能只看方向。 */
export function Stat({ props, children }: ViewProps) {
  const value = text(props.value);
  const rolling = useRolling(value ?? "");
  const change = text(props.change);
  const note = text(props.note);
  const sign = /^[+\-−]/.exec(change ?? "")?.[0];
  const Arrow = sign ? (sign === "+" ? ArrowUp : ArrowDown) : null;
  return (
    <div className="min-w-0">
      <div className="text-[13px] text-muted">{text(props.label)}</div>
      <div className="mt-1 text-[24px] leading-tight font-semibold tracking-[-0.02em] tabular-nums md:text-[28px]">
        {value === undefined ? children : <m.span>{rolling}</m.span>}
      </div>
      {(change || note) && (
        <div className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px]">
          {change && (
            <span
              className={cx(
                "inline-flex items-center gap-0.5 rounded-full px-2 leading-[21px] font-medium tabular-nums",
                pick(CHANGE, props.tone, "bg-hover text-muted"),
              )}
            >
              {Arrow && <Arrow className="h-3 w-3" />}
              {change.slice(sign?.length)}
            </span>
          )}
          {note && <span className="text-muted">{note}</span>}
        </div>
      )}
    </div>
  );
}

const CALLOUT: Record<string, { box: string; Icon: (p: { className?: string }) => ReactNode }> = {
  info: { box: "bg-accent-soft", Icon: Info },
  success: { box: "bg-ok/8", Icon: Success },
  warning: { box: "bg-warn/8", Icon: Alert },
  danger: { box: "bg-bad/8", Icon: Alert },
};

export function Callout({ props, children }: ViewProps) {
  const { box, Icon } = pick(CALLOUT, props.tone, CALLOUT.info);
  const title = text(props.title);
  return (
    <div className={cx("flex gap-3 rounded-2xl px-4 py-3.5", box)}>
      <span className={cx("mt-1 shrink-0", pick(TONE_TEXT, props.tone, TONE_TEXT.info))}>
        <Icon className="h-4 w-4" />
      </span>
      <div className="min-w-0">
        {title && <div className="font-medium">{title}</div>}
        <div className={cx(title && "text-[14px] text-muted")}>{children}</div>
      </div>
    </div>
  );
}

/** 序号用 CSS 计数器：循环和条件里的步骤也能连续编号。 */
export const Steps = ({ children }: ViewProps) => (
  <ol className="[counter-reset:step]">
    <Presence>{children}</Presence>
  </ol>
);

const STATUS: Record<string, { mark: string; line: string; label: string }> = {
  done: { mark: "bg-ok/12 text-ok", line: "bg-ok/35", label: "已完成" },
  current: {
    mark: "bg-accent text-accent-fg ring-4 ring-accent/15",
    line: "bg-line-strong",
    label: "进行中",
  },
  todo: {
    mark: "border border-line-strong text-faint",
    line: "bg-line-strong",
    label: "未开始",
  },
};

export function Step({ props, last, children }: ViewProps) {
  const status = pick(STATUS, props.status, null);
  const done = props.status === "done";
  const note = text(props.note);
  return (
    <m.li {...useAppear()} className="[counter-increment:step]">
      <div className={cx("relative flex gap-3.5", !last && "pb-5")}>
        {!last && (
          <Connector
            className={cx("top-8 bottom-1 left-[12.5px]", status?.line ?? "bg-line-strong")}
          />
        )}
        <span
          aria-label={status?.label}
          className={cx(
            "grid h-[26px] w-[26px] shrink-0 place-items-center rounded-full text-[12.5px] font-semibold tabular-nums",
            status?.mark ?? "bg-hover text-fg",
            !done && "before:content-[counter(step)]",
          )}
        >
          {done && <Check className="h-3.5 w-3.5" />}
        </span>
        <div className="min-w-0 flex-1 pt-px">
          <div className="flex flex-wrap items-baseline justify-between gap-x-3">
            <span className={cx("font-medium", props.status === "todo" && "text-muted")}>
              {text(props.title)}
            </span>
            {note && <span className="text-[13px] text-muted">{note}</span>}
          </div>
          <div className="text-[14px] text-muted">{children}</div>
        </div>
      </div>
    </m.li>
  );
}

export const Timeline = ({ children }: ViewProps) => (
  <ol>
    <Presence>{children}</Presence>
  </ol>
);

/** 连到下一项的竖线。下一项出现时才画，正好顺着长出来。 */
const Connector = ({ className }: { className: string }) => (
  <m.span
    className={cx("absolute w-px", className)}
    style={{ originY: 0 }}
    initial={{ scaleY: 0 }}
    animate={{ scaleY: 1 }}
    transition={enter(0, 0, 0.5)}
  />
);

const DOT: Record<string, string> = {
  info: "bg-accent ring-accent/15",
  success: "bg-ok ring-ok/15",
  warning: "bg-warn ring-warn/15",
  danger: "bg-bad ring-bad/15",
};

export const Event = ({ props, last, children }: ViewProps) => (
  <m.li {...useAppear()}>
    <div className={cx("relative flex gap-4", !last && "pb-5")}>
      {!last && <Connector className="top-[22px] bottom-0 left-[5.5px] bg-line-strong" />}
      <span
        className={cx(
          "mt-[6px] ml-0.5 h-2 w-2 shrink-0 rounded-full ring-4",
          pick(DOT, props.tone, "bg-faint ring-hover"),
        )}
      />
      <div className="min-w-0 flex-1">
        {/* 时间写在标题上面，不单独占一列：长短不一时，后来的内容才不会把前面的挤开。 */}
        {text(props.time) && (
          <div className="text-[13px] leading-5 text-muted tabular-nums">{text(props.time)}</div>
        )}
        {text(props.title) && <div className="font-medium">{text(props.title)}</div>}
        <div className={cx(text(props.title) && "text-[14px] text-muted")}>{children}</div>
      </div>
    </div>
  </m.li>
);
