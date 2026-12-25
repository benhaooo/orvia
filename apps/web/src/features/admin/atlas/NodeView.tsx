import type { ReactNode } from "react";

import { Avatar, cx } from "@/ui";
import {
  Clock,
  Database,
  Doc,
  Folder,
  Globe,
  Mail,
  Message,
  Monitor,
  Plug,
  Terminal,
  Users,
} from "@/ui/icons";

import type { LNode } from "./layout";

export const ICONS: Record<string, (p: { className?: string }) => ReactNode> = {
  doc: Doc,
  folder: Folder,
  message: Message,
  users: Users,
  monitor: Monitor,
  clock: Clock,
  globe: Globe,
  database: Database,
  terminal: Terminal,
  mail: Mail,
  plug: Plug,
};

interface Props {
  n: LNode;
  dim: boolean;
  selected: boolean;
  onHover: (on: boolean) => void;
  onClick: () => void;
}

export function NodeView({ n, dim, selected, onHover, onClick }: Props) {
  return (
    <button
      className={cx(
        "group absolute -translate-x-1/2 -translate-y-1/2 transition-opacity duration-300 outline-none",
        dim && "opacity-30",
      )}
      style={{ left: n.x, top: n.y }}
      onMouseEnter={() => onHover(true)}
      onMouseLeave={() => onHover(false)}
      onFocus={() => onHover(true)}
      onBlur={() => onHover(false)}
      onClick={(e) => {
        e.stopPropagation();
        onClick();
      }}
    >
      {n.kind === "core" ? (
        <Core n={n} />
      ) : n.kind === "person" ? (
        <Person n={n} selected={selected} />
      ) : n.compact ? (
        <Compact n={n} selected={selected} />
      ) : n.kind === "entry" ? (
        <Pill n={n} selected={selected} />
      ) : (
        <ResourceCard n={n} selected={selected} />
      )}
    </button>
  );
}

const lift = "transition duration-200 group-hover:-translate-y-px group-hover:shadow-float";
const ring = (selected: boolean) =>
  selected ? "border-accent ring-4 ring-accent/15" : "border-line";

function Core({ n }: { n: LNode }) {
  return (
    <>
      <span className="grid h-[88px] w-[88px] place-items-center rounded-[26px] bg-fg text-panel shadow-float transition duration-300 group-hover:scale-[1.03]">
        <svg viewBox="0 0 32 32" className="h-10 w-10">
          <circle cx="15" cy="17" r="8" fill="none" stroke="currentColor" strokeWidth="3" />
          <circle cx="22.5" cy="9.5" r="3" fill="currentColor" />
        </svg>
      </span>
      <span className="absolute top-full left-1/2 mt-3 -translate-x-1/2 text-center whitespace-nowrap">
        <span className="block text-[15px] font-semibold tracking-tight">{n.label}</span>
        <span className="mt-0.5 block text-[12.5px] text-faint">{n.sub}</span>
      </span>
    </>
  );
}

function Person({ n, selected }: { n: LNode; selected: boolean }) {
  const below = n.compact;
  return (
    <>
      <span
        className={cx(
          "block rounded-full border-2 bg-panel shadow-soft",
          lift,
          selected ? "border-accent" : "border-panel",
        )}
      >
        <Avatar
          name={n.label.replace(/^其他.*/, "…")}
          src={n.avatarUrl}
          className="h-8 w-8 text-[11px]"
        />
      </span>
      <span
        className={cx(
          "absolute whitespace-nowrap",
          below
            ? "top-full left-1/2 mt-1.5 -translate-x-1/2 text-center"
            : "top-1/2 right-full mr-3 -translate-y-1/2 text-right",
        )}
      >
        <span className="block text-[13px] leading-tight text-fg/85">{n.label}</span>
        {n.sub && (
          <span className="block text-[11.5px] leading-tight text-faint tabular-nums">{n.sub}</span>
        )}
      </span>
    </>
  );
}

function Pill({ n, selected }: { n: LNode; selected: boolean }) {
  const Icon = n.icon ? ICONS[n.icon] : null;
  return (
    <span
      className={cx(
        "flex h-9 items-center gap-2 rounded-full border bg-panel pr-3.5 pl-1.5 whitespace-nowrap shadow-soft",
        lift,
        ring(selected),
      )}
    >
      <span className="grid h-6 w-6 place-items-center rounded-full bg-sunken text-muted">
        {Icon && <Icon className="h-3.5 w-3.5" />}
      </span>
      <span className="text-[13.5px]">{n.label}</span>
      {n.sub && <span className="text-[12.5px] text-faint tabular-nums">{n.sub}</span>}
    </span>
  );
}

function ResourceCard({ n, selected }: { n: LNode; selected: boolean }) {
  const Icon = n.icon ? ICONS[n.icon] : null;
  return (
    <span
      className={cx(
        "flex h-[50px] w-[172px] items-center gap-2.5 rounded-2xl border px-2.5 text-left",
        n.ghost
          ? "border-dashed border-line-strong bg-panel/70"
          : cx("bg-panel shadow-soft", lift, ring(selected)),
        n.ghost && selected && "border-accent",
      )}
    >
      <span
        className={cx(
          "grid h-8 w-8 shrink-0 place-items-center rounded-[10px]",
          n.ghost ? "bg-sunken text-faint" : "bg-accent-soft text-accent",
        )}
      >
        {Icon && <Icon className="h-4 w-4" />}
      </span>
      <span className="min-w-0">
        <span
          className={cx(
            "block truncate text-[13.5px] leading-tight font-medium",
            n.ghost && "font-normal text-muted",
          )}
        >
          {n.label}
        </span>
        <span className="mt-0.5 block truncate text-[12px] leading-tight text-faint">{n.sub}</span>
      </span>
    </span>
  );
}

function Compact({ n, selected }: { n: LNode; selected: boolean }) {
  const Icon = n.icon ? ICONS[n.icon] : null;
  const resource = n.kind === "resource";
  return (
    <>
      <span
        className={cx(
          "grid place-items-center rounded-full border bg-panel shadow-soft",
          resource ? "h-11 w-11 text-accent" : "h-10 w-10 text-muted",
          ring(selected),
        )}
      >
        {Icon && <Icon className="h-[18px] w-[18px]" />}
      </span>
      <span className="absolute top-full left-1/2 mt-1.5 -translate-x-1/2 text-center whitespace-nowrap">
        <span className="block text-[12px] leading-tight">{n.label}</span>
        {n.sub && <span className="block text-[11px] leading-tight text-faint">{n.sub}</span>}
      </span>
    </>
  );
}
