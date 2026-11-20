import type { HTMLAttributes, ReactNode, TdHTMLAttributes, ThHTMLAttributes } from "react";
import { cx } from "./cx";

/** A data table that scrolls sideways on narrow screens. */
export function Table({ minWidth = 640, children }: { minWidth?: number; children: ReactNode }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-[13.5px]" style={{ minWidth }}>
        {children}
      </table>
    </div>
  );
}

export const Th = ({ className, ...p }: ThHTMLAttributes<HTMLTableCellElement>) => <th {...p} className={cx("px-4 py-2.5 text-left text-[12px] font-medium whitespace-nowrap text-faint", className)} />;
export const Tr = ({ className, ...p }: HTMLAttributes<HTMLTableRowElement>) => <tr {...p} className={cx("border-b border-line last:border-0", className)} />;
export const Td = ({ className, ...p }: TdHTMLAttributes<HTMLTableCellElement>) => <td {...p} className={cx("px-4 py-3 align-middle", className)} />;
