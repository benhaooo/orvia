import { useMemo, useState, type CSSProperties } from "react";

import { cx } from "@/ui";

import { useSheetData } from "../api";
import type { CellStyle, SheetPage } from "../types";
import { Notice, Waiting, type ViewerProps } from "./common";

import "./sheet.css";

const ROW_HEADER = 44;

export function SheetView({ id }: ViewerProps) {
  const { data, error } = useSheetData(id);
  const [index, setIndex] = useState(0);
  if (error) return <Notice tone="bad">打不开这个表格，请下载后查看</Notice>;
  if (!data) return <Waiting text="正在打开…" />;
  const page = data.sheets[Math.min(index, data.sheets.length - 1)];
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {page.truncated && (
        <p className="shrink-0 border-b border-line bg-sunken px-4 py-1.5 text-[12px] text-warn">
          表格太大，只显示了左上角一部分，完整内容请下载查看
        </p>
      )}
      <div className="sheet-paper min-h-0 flex-1 overflow-auto">
        <Grid key={page.name} page={page} styles={data.styles} />
      </div>
      <nav
        aria-label="工作表"
        className="flex shrink-0 gap-1 overflow-x-auto border-t border-line bg-panel px-2 py-1.5"
      >
        {data.sheets.map((s, i) => (
          <button
            key={s.name}
            type="button"
            aria-current={s === page}
            onClick={() => setIndex(i)}
            className={cx(
              "shrink-0 rounded-md px-3 py-1 text-[12.5px]",
              s === page ? "bg-hover font-medium text-fg" : "text-muted hover:bg-hover/60",
            )}
          >
            {s.name}
          </button>
        ))}
      </nav>
    </div>
  );
}

function Grid({ page, styles }: { page: SheetPage; styles: CellStyle[] }) {
  const { columns, rows } = useMemo(() => gridOf(page), [page]);
  const width = ROW_HEADER + page.colWidths.reduce((a, b) => a + b, 0);

  if (rows.length === 0) return <Notice>这个工作表是空的</Notice>;
  return (
    <table className="sheet-grid" style={{ width }}>
      <colgroup>
        <col style={{ width: ROW_HEADER }} />
        {columns.map((col) => (
          <col key={col.name} style={{ width: col.width }} />
        ))}
      </colgroup>
      <thead>
        <tr>
          <th scope="col" aria-label="行号" />
          {columns.map((col) => (
            <th key={col.name} scope="col">
              {col.name}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((row) => (
          <tr key={row.n}>
            <th scope="row">{row.n}</th>
            {row.cells.map(({ name, cell, span }) => (
              <td
                key={name}
                rowSpan={span?.rs}
                colSpan={span?.cs}
                style={cellStyle(cell?.v ?? "", styles[cell?.s ?? 0])}
              >
                {cell?.v}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** 合并区域只在左上角那一格画出来，其余被盖住的格子跳过。 */
function gridOf(page: SheetPage) {
  const spans = new Map<string, { rs: number; cs: number }>();
  const covered = new Set<string>();
  for (const m of page.merges) {
    spans.set(`${m.r}:${m.c}`, { rs: m.rs, cs: m.cs });
    for (let r = m.r; r < m.r + m.rs; r++)
      for (let c = m.c; c < m.c + m.cs; c++) if (r !== m.r || c !== m.c) covered.add(`${r}:${c}`);
  }
  const columns = page.colWidths.map((width, c) => ({ name: columnName(c), width }));
  const rows = page.cells.map((cells, r) => ({
    n: r + 1,
    cells: cells.flatMap((cell, c) =>
      covered.has(`${r}:${c}`) ? [] : [{ name: columnName(c), cell, span: spans.get(`${r}:${c}`) }],
    ),
  }));
  return { columns, rows };
}

const NUMBER = /^[-+]?[\d,]*\.?\d+%?$/;

function cellStyle(value: string, s: CellStyle): CSSProperties {
  return {
    fontWeight: s.b ? 600 : undefined,
    fontStyle: s.i ? "italic" : undefined,
    color: s.color,
    backgroundColor: s.bg,
    // 没有设置对齐时和 Excel 一样：数字靠右，文字靠左
    textAlign: s.align ?? (NUMBER.test(value) ? "right" : "left"),
    whiteSpace: s.wrap ? "pre-wrap" : "pre",
  };
}

function columnName(index: number) {
  let name = "";
  for (let n = index + 1; n > 0; n = Math.floor((n - 1) / 26))
    name = String.fromCharCode(65 + ((n - 1) % 26)) + name;
  return name;
}
