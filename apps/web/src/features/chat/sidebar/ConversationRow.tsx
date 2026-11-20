import { useState } from "react";
import { linkClick } from "@/app/router";
import { useFrame } from "@/layout/AppFrame";
import { fmtAgo } from "@/lib/format";
import { Menu, MenuItem, confirmDialog, cx } from "@/ui";
import { More, Pencil, Trash } from "@/ui/icons";
import { convTitle, KIND_LABEL } from "../labels";
import { useRemoveConversation, useRenameConversation } from "../api";
import type { ConversationSummary } from "../types";

/**
 * One conversation in the sidebar. Selected: a soft background and an accent bar on the left.
 * `tag` shows its kind (in mixed lists); web conversations can be renamed (double-click) and deleted.
 */
export function ConversationRow({ c, active, tag, indent }: { c: ConversationSummary; active: boolean; tag?: boolean; indent?: boolean }) {
  const rename = useRenameConversation();
  const remove = useRemoveConversation();
  const frame = useFrame();
  const [editing, setEditing] = useState(false);
  const title = convTitle(c);
  const isWeb = c.kind === "web";

  if (editing) {
    return (
      <input
        autoFocus
        defaultValue={title}
        onBlur={(e) => {
          setEditing(false);
          const v = e.target.value.trim();
          if (v && v !== title) rename.mutate({ id: c.id, title: v });
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter") (e.target as HTMLInputElement).blur();
          if (e.key === "Escape") setEditing(false);
        }}
        className="w-full rounded-lg border border-accent/60 bg-panel px-3 py-[7px] text-[14px] outline-none"
      />
    );
  }

  return (
    <a
      href={`/c/${c.id}`}
      onClick={(e) => {
        linkClick(`/c/${c.id}`)(e);
        frame.closeDrawer();
      }}
      onDoubleClick={() => isWeb && setEditing(true)}
      className={cx(
        "group relative flex items-center gap-2 rounded-lg py-[7px] pr-2 text-[14px]",
        indent ? "pl-9" : "pl-3",
        active ? "bg-hover text-fg" : "text-fg/85 hover:bg-hover/70",
      )}
    >
      {active && <span className="absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-full bg-accent" />}
      {c.running && <span className="h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-accent" />}
      <span className="min-w-0 flex-1 truncate">{title}</span>
      {tag && c.kind !== "web" && <span className="shrink-0 text-[12px] text-faint">{KIND_LABEL[c.kind]}</span>}
      <span className={cx("shrink-0 text-[12px] text-faint tabular-nums", isWeb && "group-hover:hidden group-has-[[data-state=open]]:hidden")}>
        {fmtAgo(c.updatedAt)}
      </span>
      {isWeb && (
        <Menu
          align="end"
          trigger={
            <button
              onClick={(e) => {
                e.preventDefault();
                e.stopPropagation();
              }}
              className="hidden h-5 w-5 shrink-0 place-items-center rounded text-muted group-hover:grid hover:bg-line data-[state=open]:grid data-[state=open]:bg-line"
              aria-label="更多操作"
            >
              <More className="h-4 w-4" />
            </button>
          }
        >
          <MenuItem icon={<Pencil className="h-4 w-4" />} onSelect={() => setEditing(true)}>
            重命名
          </MenuItem>
          <MenuItem
            danger
            icon={<Trash className="h-4 w-4" />}
            onSelect={async () => {
              if (
                await confirmDialog({ title: `删除「${title}」？`, body: "删除后在列表里看不到，管理员仍可在审计中查到。", confirmLabel: "删除", danger: true })
              )
                remove.mutate(c.id);
            }}
          >
            删除
          </MenuItem>
        </Menu>
      )}
    </a>
  );
}
