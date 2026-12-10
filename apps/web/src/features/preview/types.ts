/** 对应后端 files.PreviewKind */
export type PreviewKind = "none" | "pdf" | "office" | "sheet" | "image" | "markdown" | "text";

/** 对应后端 files.PreviewStatus */
export type PreviewStatus = "ready" | "pending" | "none";

export interface PreviewState {
  kind: PreviewKind;
  status: PreviewStatus;
  /** 上次生成失败的原因，只在 pending 且正在重试时有值 */
  retry?: string;
}

export interface PreviewFile {
  id: string;
  name: string;
}

/** 对应后端 internal/files/preview_sheet.go 的 sheetData */
export interface SheetData {
  sheets: SheetPage[];
  /** styles[0] 是空样式 */
  styles: CellStyle[];
}

export interface SheetPage {
  name: string;
  truncated: boolean;
  colWidths: number[];
  merges: { r: number; c: number; rs: number; cs: number }[];
  /** 每行长度相同；null 表示没有内容也没有样式的单元格 */
  cells: ({ v: string; s?: number } | null)[][];
}

export interface CellStyle {
  b?: boolean;
  i?: boolean;
  color?: string;
  bg?: string;
  align?: "left" | "center" | "right";
  wrap?: boolean;
}
