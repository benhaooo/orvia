import { useRef, useState, type MouseEvent, type PointerEvent } from "react";

/** 移动不到这么远算点击，不算拖动。 */
const SLOP = 4;
const REACH = 80;
/** 头像离顶边只有 8px，再往上会被裁掉。 */
const REACH_UP = 8;

/** 指针移动多少，东西跟着走多少：越拖越费力，再远也到不了上限。 */
export function stretch(dx: number, dy: number) {
  const k = REACH / (REACH + Math.hypot(dx, dy));
  return { x: dx * k, y: Math.max(dy * k, -REACH_UP) };
}

/**
 * 抓住拖一拖，松手回到原位。`handlers` 放在接收指针的元素上，`target` 放在跟着移动的元素上，
 * 弹回去的过渡由调用方在 `dragging` 为 false 时加。拖动结束也会触发 click，用 `moved` 区分。
 */
export function useGrab<T extends HTMLElement>() {
  const target = useRef<T>(null);
  const start = useRef<{ x: number; y: number } | null>(null);
  const moved = useRef(false);
  const [dragging, setDragging] = useState(false);

  function release() {
    start.current = null;
    setDragging(false);
    if (target.current) target.current.style.transform = "";
  }

  const handlers = {
    onPointerDown(e: PointerEvent) {
      if (e.button !== 0) return;
      e.currentTarget.setPointerCapture(e.pointerId);
      start.current = { x: e.clientX, y: e.clientY };
      moved.current = false;
    },
    onPointerMove(e: PointerEvent) {
      if (!start.current || !target.current) return;
      const dx = e.clientX - start.current.x;
      const dy = e.clientY - start.current.y;
      if (!moved.current && Math.hypot(dx, dy) < SLOP) return;
      moved.current = true;
      setDragging(true);
      const { x, y } = stretch(dx, dy);
      target.current.style.transform = `translate(${x}px, ${y}px) rotate(${-x / 5}deg)`;
    },
    onPointerUp: release,
    onPointerCancel: release,
    // 不抢走输入框的焦点，也不选中旁边的文字。
    onMouseDown: (e: MouseEvent) => e.preventDefault(),
  };
  return { target, moved, dragging, handlers };
}
