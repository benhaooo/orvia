import { useState, type ComponentType } from "react";

import { Badge, Tooltip } from "@/ui";
import { Download } from "@/ui/icons";

import { fileUrl, usePreviewState } from "./api";
import type { PreviewFile, PreviewKind } from "./types";
import { Notice, ToolbarSlot, Waiting, type ViewerProps } from "./views/common";
import { ImageView } from "./views/ImageView";
import { NoPreview } from "./views/NoPreview";
import { PdfFile } from "./views/PdfFile";
import { SheetView } from "./views/SheetView";
import { MarkdownView, TextView } from "./views/TextView";

// 原文件是 PDF 和 Office 转出的 PDF 用同一个组件：两者都从 /preview/content 读 PDF
const VIEWERS: Record<PreviewKind, ComponentType<ViewerProps>> = {
  pdf: PdfFile,
  office: PdfFile,
  sheet: SheetView,
  image: ImageView,
  markdown: MarkdownView,
  text: TextView,
  none: NoPreview,
};

const LABEL: Record<PreviewKind, string> = {
  pdf: "PDF",
  office: "文档",
  sheet: "表格",
  image: "图片",
  markdown: "Markdown",
  text: "文本",
  none: "文件",
};

/** 一个文件的预览：顶部是文件名和下载，下面按预览方式显示内容。预览还在生成时显示等待。 */
export function FileView({ file }: { file: PreviewFile }) {
  const { data, error, isLoading, late } = usePreviewState(file.id);
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-line pr-2 pl-5 text-[12px] text-faint">
        {data && <Badge>{LABEL[data.kind]}</Badge>}
        <span className="min-w-0 flex-1 truncate">{file.name}</span>
        <div
          ref={setSlot}
          className="flex shrink-0 items-center gap-0.5 border-r border-line pr-2 empty:hidden"
        />
        <Tooltip content="下载">
          <a
            href={fileUrl(file.id)}
            download={file.name}
            aria-label={`下载 ${file.name}`}
            className="grid h-8 w-8 shrink-0 place-items-center rounded-lg text-muted hover:bg-hover hover:text-fg"
          >
            <Download className="h-4 w-4" />
          </a>
        </Tooltip>
      </div>
      <ToolbarSlot.Provider value={slot}>
        {isLoading ? (
          <Waiting text="正在打开…" />
        ) : error ? (
          <Notice tone="bad">{error.message}</Notice>
        ) : data?.status === "pending" ? (
          late ? (
            <Notice>预览还没生成好，请稍后再打开，或下载后查看</Notice>
          ) : (
            <Waiting
              text={
                data.retry
                  ? `上次转换没成功（${data.retry}），正在重试…`
                  : "正在生成预览，通常十几秒…"
              }
            />
          )
        ) : data?.status === "ready" ? (
          <Viewer kind={data.kind} file={file} />
        ) : (
          <NoPreview />
        )}
      </ToolbarSlot.Provider>
    </div>
  );
}

function Viewer({ kind, file }: { kind: PreviewKind; file: PreviewFile }) {
  const View = VIEWERS[kind];
  return <View id={file.id} name={file.name} />;
}
