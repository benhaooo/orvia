import { DropdownMenu as M } from "radix-ui";
import type { ReactNode } from "react";

import { cx } from "./cx";

/** 由触发器打开的下拉菜单（trigger 子节点必须支持透传 ref）。 */
export function Menu({
  trigger,
  children,
  align = "start",
  side = "bottom",
}: {
  trigger: ReactNode;
  children: ReactNode;
  align?: "start" | "center" | "end";
  side?: "top" | "right" | "bottom" | "left";
}) {
  return (
    <M.Root>
      <M.Trigger asChild>{trigger}</M.Trigger>
      <M.Portal>
        <M.Content
          align={align}
          side={side}
          sideOffset={6}
          collisionPadding={8}
          className="pop z-50 min-w-[180px] rounded-xl border border-line bg-panel p-1 shadow-float"
        >
          {children}
        </M.Content>
      </M.Portal>
    </M.Root>
  );
}

export function MenuItem({
  icon,
  danger,
  disabled,
  onSelect,
  children,
}: {
  icon?: ReactNode;
  danger?: boolean;
  disabled?: boolean;
  onSelect: () => void;
  children: ReactNode;
}) {
  return (
    <M.Item
      onSelect={onSelect}
      disabled={disabled}
      className={cx(
        "flex cursor-default items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-[13.5px] outline-none select-none data-[disabled]:opacity-50 data-[highlighted]:bg-hover",
        danger ? "text-bad" : "text-fg",
      )}
    >
      {icon && <span className={cx("shrink-0", danger ? "text-bad" : "text-muted")}>{icon}</span>}
      {children}
    </M.Item>
  );
}

export const MenuSeparator = () => <M.Separator className="my-1 h-px bg-line" />;

export function MenuLabel({ children }: { children: ReactNode }) {
  return <M.Label className="px-2.5 pt-1.5 pb-1 text-[12px] text-faint">{children}</M.Label>;
}
