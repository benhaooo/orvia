import type { PreviewFile } from "@/features/preview";

/** 右侧面板里的一个 tab：一个文件的预览 */
export interface PanelTab {
  key: string;
  title: string;
  file: PreviewFile;
}
