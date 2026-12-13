import { createContext, useContext, type ReactNode } from "react";
import { createPortal } from "react-dom";

import { Spinner } from "@/ui/icons";

export interface ViewerProps {
  id: string;
  name: string;
}

/** 有内边距、纵向滚动的显示区域。表格自己管滚动，不用它。 */
export function Scroll({ children }: { children: ReactNode }) {
  return <div className="min-h-0 flex-1 overflow-y-auto bg-sunken/50 px-5 py-4">{children}</div>;
}

export function Waiting({ text }: { text: string }) {
  return (
    <div className="flex items-center justify-center gap-2 py-16 text-sm text-faint">
      <Spinner className="h-4 w-4" />
      {text}
    </div>
  );
}

export function Notice({
  tone = "faint",
  children,
}: {
  tone?: "faint" | "bad";
  children: ReactNode;
}) {
  return (
    <p
      className={
        tone === "bad"
          ? "py-16 text-center text-sm text-bad"
          : "py-16 text-center text-sm text-faint"
      }
    >
      {children}
    </p>
  );
}

/** 预览头部右侧的位置，显示组件可以把自己的控件（例如 PDF 的页数和缩放）放进去 */
export const ToolbarSlot = createContext<HTMLElement | null>(null);

export function Toolbar({ children }: { children: ReactNode }) {
  const slot = useContext(ToolbarSlot);
  return slot ? createPortal(children, slot) : null;
}
