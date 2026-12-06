import type { ReactNode } from "react";
import { linkClick } from "@/app/router";
import { Avatar, Menu, MenuItem, MenuLabel, MenuSeparator, Tooltip, cx } from "@/ui";
import { Key, Logout } from "@/ui/icons";

/** Narrow column of top-level destinations (agents, admin) on the canvas, with the account at the bottom. */
export function Rail({ children, bottom }: { children: ReactNode; bottom?: ReactNode }) {
  return (
    <nav className="flex h-full w-[76px] flex-col items-center py-3">
      <a href="/" onClick={linkClick("/")} className="mb-4 grid h-11 w-11 place-items-center rounded-[14px] bg-fg text-panel shadow-soft" aria-label="Orvia">
        <svg viewBox="0 0 32 32" className="h-6 w-6">
          <circle cx="15" cy="17" r="8" fill="none" stroke="currentColor" strokeWidth="3.2" />
          <circle cx="22.5" cy="9.5" r="3" fill="currentColor" />
        </svg>
      </a>
      <div className="flex min-h-0 flex-1 flex-col items-center gap-1 overflow-y-auto">{children}</div>
      <div className="mt-2 flex flex-col items-center gap-2">{bottom}</div>
    </nav>
  );
}

/** One destination: an icon or avatar with a short label; a badge for things waiting. `square` rings a picture that has no round frame of its own. */
export function RailItem({
  to,
  label,
  active,
  badge,
  square,
  onSelect,
  children,
}: {
  to: string;
  label: string;
  active?: boolean;
  badge?: number;
  square?: boolean;
  onSelect?: () => void;
  children: ReactNode;
}) {
  return (
    <Tooltip content={label} side="right">
      <a
        href={to}
        onClick={(e) => {
          onSelect?.();
          linkClick(to)(e);
        }}
        className="group flex w-[68px] flex-col items-center gap-1 rounded-xl py-1.5"
      >
        <span
          className={cx(
            "relative p-[3px] transition",
            square ? "rounded-[14px]" : "rounded-full",
            active ? "ring-2 ring-accent" : "ring-2 ring-transparent group-hover:ring-line-strong",
          )}
        >
          {children}
          {!!badge && (
            <span className="absolute -top-1 -right-1 grid h-[18px] min-w-[18px] place-items-center rounded-full bg-bad px-1 text-[10px] font-semibold text-white ring-2 ring-canvas">
              {badge}
            </span>
          )}
        </span>
        <span className={cx("max-w-full truncate px-0.5 text-[11px] leading-tight", active ? "font-medium text-fg" : "text-muted group-hover:text-fg")}>
          {label}
        </span>
      </a>
    </Tooltip>
  );
}

/** The signed-in person; click for a small menu. */
export function AccountButton({
  name,
  avatarUrl,
  role,
  onGrants,
  onLogout,
}: {
  name: string;
  avatarUrl: string | null;
  role: string;
  onGrants: () => void;
  onLogout: () => void;
}) {
  return (
    <Menu
      side="right"
      align="end"
      trigger={
        <button
          className="rounded-full ring-2 ring-transparent outline-none transition hover:ring-line-strong focus-visible:ring-accent/40 data-[state=open]:ring-line-strong"
          aria-label="账号"
        >
          <Avatar name={name} src={avatarUrl} className="h-9 w-9 text-xs" />
        </button>
      }
    >
      <MenuLabel>
        <span className="block text-[13.5px] font-medium text-fg">{name}</span>
        {role}
      </MenuLabel>
      <MenuSeparator />
      <MenuItem icon={<Key className="h-4 w-4" />} onSelect={onGrants}>
        我的授权
      </MenuItem>
      <MenuItem icon={<Logout className="h-4 w-4" />} onSelect={onLogout}>
        退出登录
      </MenuItem>
    </Menu>
  );
}
