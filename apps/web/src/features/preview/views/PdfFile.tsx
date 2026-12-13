import { lazy, Suspense } from "react";

import { previewContentUrl } from "../api";
import { Scroll, Waiting, type ViewerProps } from "./common";

// pdf.js 体积较大，第一次打开 PDF 时才加载
const PdfView = lazy(() => import("./PdfView"));

export function PdfFile({ id }: ViewerProps) {
  return (
    <Scroll>
      <Suspense fallback={<Waiting text="正在打开…" />}>
        <PdfView url={previewContentUrl(id)} />
      </Suspense>
    </Scroll>
  );
}
