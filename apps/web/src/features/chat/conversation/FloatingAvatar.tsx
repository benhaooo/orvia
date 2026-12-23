import { useEffect, useState } from "react";

import { PixelAvatar, type Persona } from "@/features/persona";
import { cx } from "@/ui";

import type { ReplyBlock } from "../blocks";
import { useAvatarState } from "./avatarState";
import { useGrab } from "./grab";

/**
 * 悬浮在顶边正中的智能体头像，整个会话只有这一个，动作跟着最新一段回复走。
 * 放在滚动内容的最前面：开头自己占位，往下滚时贴住顶边，消息从下面经过。
 * 可以抓起来拖一拖，点一下会蹦一下。
 */
export function FloatingAvatar({
  name,
  persona,
  reply,
  loaded,
}: {
  /** 界面上不显示名字，只给读屏软件用。 */
  name: string | undefined;
  persona: Persona | undefined;
  reply: ReplyBlock | undefined;
  /** 还不知道是哪个智能体时只占位，否则会先闪一下默认形象。 */
  loaded: boolean;
}) {
  const working = useAvatarState(reply);
  const { target, moved, dragging, handlers } = useGrab<HTMLDivElement>();
  const [pokes, setPokes] = useState(0);
  useEffect(() => {
    if (!pokes) return;
    // 正好蹦完一下。
    const timer = setTimeout(() => setPokes(0), 1000);
    return () => clearTimeout(timer);
  }, [pokes]);
  // 回复过程中点它不蹦，免得被当成回复完成。
  const state = dragging ? "held" : !working.animate && pokes ? "happy" : working.state;

  return (
    <div className="pointer-events-none sticky top-2 z-10 mx-auto mt-2 mb-6 h-12 w-12 shrink-0">
      <div
        ref={target}
        className={cx(
          "relative h-full w-full origin-top",
          !dragging &&
            "transition-transform duration-[450ms] ease-[cubic-bezier(0.34,1.7,0.5,1)] motion-reduce:transition-none",
        )}
      >
        {/* 没有外框，靠一圈向外渐淡的模糊和文字隔开。只模糊不垫颜色时，字会在头像边上糊成灰影。 */}
        <div className="absolute -inset-7 bg-panel/65 [mask-image:radial-gradient(closest-side,black_35%,transparent)] backdrop-blur-sm" />
        {loaded && (
          <button
            type="button"
            // 只是好玩，键盘操作时不用停在这里。
            tabIndex={-1}
            aria-label={name}
            {...handlers}
            onClick={() => !moved.current && setPokes((n) => n + 1)}
            className={cx(
              "pointer-events-auto relative block h-full w-full touch-none transition-transform duration-150 select-none",
              dragging ? "cursor-grabbing" : "cursor-grab active:scale-90 active:cursor-grabbing",
            )}
          >
            <PixelAvatar
              persona={persona}
              state={state}
              animate={working.animate || dragging || pokes > 0}
              size={48}
              className="fade-up overflow-visible"
            />
          </button>
        )}
      </div>
    </div>
  );
}
