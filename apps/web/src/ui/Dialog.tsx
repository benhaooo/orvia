import { Dialog as D } from "radix-ui";
import type { ReactNode } from "react";

import { cx } from "./cx";
import { X } from "./icons";

const overlay = "overlay fixed inset-0 z-40 bg-black/25 backdrop-blur-[2px] dark:bg-black/60";

function CloseX() {
  return (
    <D.Close
      className="grid h-8 w-8 place-items-center rounded-lg text-muted outline-none hover:bg-hover hover:text-fg focus-visible:ring-4 focus-visible:ring-accent/15"
      aria-label="关闭"
    >
      <X className="h-4 w-4" />
    </D.Close>
  );
}

export function Dialog({
  open,
  onOpenChange,
  title,
  description,
  footer,
  width = "w-[min(480px,calc(100vw-32px))]",
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  footer?: ReactNode;
  width?: string;
  children?: ReactNode;
}) {
  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay className={overlay} />
        <D.Content
          className={cx(
            "pop fixed top-1/2 left-1/2 z-50 flex max-h-[calc(100dvh-32px)] -translate-x-1/2 -translate-y-1/2 flex-col rounded-2xl border border-line bg-panel shadow-float outline-none",
            width,
          )}
        >
          <div className="flex shrink-0 items-start gap-3 px-5 pt-5">
            <div className="min-w-0 flex-1">
              <D.Title className="text-[16px] font-semibold tracking-tight">{title}</D.Title>
              {description ? (
                <D.Description className="mt-1 text-[13.5px] leading-relaxed text-muted">
                  {description}
                </D.Description>
              ) : (
                <D.Description className="sr-only">{title}</D.Description>
              )}
            </div>
            <CloseX />
          </div>
          {children && <div className="min-h-0 flex-1 overflow-y-auto px-5 pt-4">{children}</div>}
          {footer && (
            <div className="flex shrink-0 flex-wrap justify-end gap-2 px-5 pt-5 pb-5">{footer}</div>
          )}
          {!footer && <div className="h-5 shrink-0" />}
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}

export function Sheet({
  open,
  onOpenChange,
  title,
  description,
  footer,
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  footer?: ReactNode;
  children: ReactNode;
}) {
  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay className={overlay} />
        <D.Content className="sheet fixed inset-y-2 right-2 z-50 flex w-[min(560px,calc(100vw-16px))] flex-col rounded-2xl border border-line bg-panel shadow-float outline-none">
          <div className="flex shrink-0 items-start gap-3 border-b border-line px-5 py-4">
            <div className="min-w-0 flex-1">
              <D.Title className="text-[16px] font-semibold tracking-tight">{title}</D.Title>
              {description ? (
                <D.Description className="mt-0.5 text-[13px] text-muted">
                  {description}
                </D.Description>
              ) : (
                <D.Description className="sr-only">{title}</D.Description>
              )}
            </div>
            <CloseX />
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto px-5 py-5">{children}</div>
          {footer && (
            <div className="flex shrink-0 justify-end gap-2 border-t border-line px-5 py-3.5">
              {footer}
            </div>
          )}
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}
