import type { ReactNode } from "react";

import { cx } from "./cx";
import { Spinner } from "./icons";

export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <section className={cx("rounded-2xl border border-line bg-panel shadow-soft", className)}>
      {children}
    </section>
  );
}

export function Empty({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div className={cx("px-4 py-12 text-center text-sm text-faint", className)}>{children}</div>
  );
}

export function Loading({ className = "h-40" }: { className?: string }) {
  return (
    <div className={cx("grid place-items-center", className)}>
      <Spinner className="h-5 w-5 text-faint" />
    </div>
  );
}

export function Failed({
  error,
  onRetry,
  className = "h-40",
}: {
  error: Error | null;
  onRetry?: () => void;
  className?: string;
}) {
  return (
    <div className={cx("grid place-items-center px-4 text-center", className)}>
      <div>
        <p className="text-[13.5px] text-muted">没能加载：{error?.message || "网络或服务出错"}</p>
        {onRetry && (
          <button
            type="button"
            onClick={onRetry}
            className="mt-2 text-[13px] text-accent hover:underline"
          >
            重试
          </button>
        )}
      </div>
    </div>
  );
}
