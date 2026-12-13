import {
  GlobalWorkerOptions,
  TextLayer,
  getDocument,
  type PDFDocumentProxy,
  type RenderTask,
} from "pdfjs-dist";
import workerUrl from "pdfjs-dist/build/pdf.worker.min.mjs?url";
import { useEffect, useRef, useState, type CSSProperties } from "react";

import { IconButton, Tooltip } from "@/ui";
import { Minus, Plus, Spinner } from "@/ui/icons";

import { Toolbar } from "./common";

import "./pdf.css";

GlobalWorkerOptions.workerSrc = workerUrl;

const ZOOMS = [0.5, 0.75, 1, 1.25, 1.5, 2, 3];
// 浏览器会拒绝过大的 canvas（如 iOS Safari 上限约 1670 万像素），超大页面需降低像素比以保证可渲染
const MAX_PIXELS = 16_000_000;

type Size = { w: number; h: number };
type PageInfo = { n: number; size: Size };

export default function PdfView({ url }: { url: string }) {
  const box = useRef<HTMLDivElement>(null);
  const [doc, setDoc] = useState<PDFDocumentProxy | null>(null);
  const [pages, setPages] = useState<PageInfo[]>([]);
  const [error, setError] = useState("");
  const [width, setWidth] = useState(0);
  const [zoom, setZoom] = useState(1);

  useEffect(() => {
    const task = getDocument({
      url,
      cMapUrl: "/pdfjs/cmaps/",
      cMapPacked: true,
      standardFontDataUrl: "/pdfjs/standard_fonts/",
      wasmUrl: "/pdfjs/wasm/",
      iccUrl: "/pdfjs/iccs/",
    });
    let live = true;
    task.promise
      .then(async (d) => {
        const out = await Promise.all(
          Array.from({ length: d.numPages }, async (_, i) => {
            const v = (await d.getPage(i + 1)).getViewport({ scale: 1 });
            return { n: i + 1, size: { w: v.width, h: v.height } };
          }),
        );
        if (live) {
          setPages(out);
          setDoc(d);
        }
      })
      .catch(() => live && setError("打不开这个文件，请下载后查看"));
    return () => {
      live = false;
      void task.destroy();
    };
  }, [url]);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // 默认按容器宽度自适应，但基础缩放限制在 0.5x~2.5x 之间（过宽页面改用横向滚动）
  const scaleOf = (s: Size) => Math.min(Math.max(width / s.w, 0.5), 2.5) * zoom;
  const step = (d: number) =>
    setZoom((z) => ZOOMS[Math.min(Math.max(ZOOMS.indexOf(z) + d, 0), ZOOMS.length - 1)]);

  return (
    <div>
      {doc && (
        <Toolbar>
          <span className="px-1.5 text-muted tabular-nums">共 {doc.numPages} 页</span>
          <IconButton
            label="缩小"
            className="h-7 w-7"
            disabled={zoom === ZOOMS[0]}
            onClick={() => step(-1)}
          >
            <Minus className="h-3.5 w-3.5" />
          </IconButton>
          <Tooltip content="适应宽度">
            <button
              type="button"
              className="h-7 w-12 rounded-lg text-muted tabular-nums hover:bg-hover hover:text-fg"
              onClick={() => setZoom(1)}
            >
              {Math.round(zoom * 100)}%
            </button>
          </Tooltip>
          <IconButton
            label="放大"
            className="h-7 w-7"
            disabled={zoom === ZOOMS[ZOOMS.length - 1]}
            onClick={() => step(1)}
          >
            <Plus className="h-3.5 w-3.5" />
          </IconButton>
        </Toolbar>
      )}
      <div ref={box} className="space-y-4 overflow-x-auto">
        {error ? (
          <p className="py-16 text-center text-sm text-bad">{error}</p>
        ) : !doc || !width ? (
          <div className="flex items-center justify-center gap-2 py-16 text-sm text-faint">
            <Spinner className="h-4 w-4" />
            正在打开…
          </div>
        ) : (
          pages.map((p) => (
            <Page key={p.n} doc={doc} n={p.n} size={p.size} scale={scaleOf(p.size)} />
          ))
        )}
      </div>
    </div>
  );
}

function Page({
  doc,
  n,
  size,
  scale,
}: {
  doc: PDFDocumentProxy;
  n: number;
  size: Size;
  scale: number;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [seen, setSeen] = useState(false);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) {
        setSeen(true);
        io.disconnect();
      }
    });
    io.observe(el);
    return () => io.disconnect();
  }, []);

  useEffect(() => {
    const el = ref.current;
    if (!seen || !el) return;
    let cancelled = false;
    let task: RenderTask | null = null;
    let text: TextLayer | null = null;
    void doc.getPage(n).then((page) => {
      if (cancelled) return;
      const viewport = page.getViewport({ scale });
      const ratio = Math.min(
        window.devicePixelRatio || 1,
        Math.sqrt(MAX_PIXELS / (viewport.width * viewport.height)),
      );
      const canvas = document.createElement("canvas");
      canvas.width = Math.floor(viewport.width * ratio);
      canvas.height = Math.floor(viewport.height * ratio);
      const layer = document.createElement("div");
      layer.className = "textLayer";
      task = page.render({
        canvas,
        viewport,
        transform: ratio === 1 ? undefined : [ratio, 0, 0, ratio, 0, 0],
      });
      task.promise
        .then(() => {
          if (cancelled) return;
          el.replaceChildren(canvas, layer);
          text = new TextLayer({
            textContentSource: page.streamTextContent(),
            container: layer,
            viewport,
          });
          return text.render();
        })
        .catch(() => {});
    });
    return () => {
      cancelled = true;
      task?.cancel();
      text?.cancel();
    };
  }, [seen, doc, n, scale]);

  const style = {
    width: size.w * scale,
    height: size.h * scale,
    "--total-scale-factor": scale,
  } as CSSProperties;
  return (
    <div
      ref={ref}
      className="pdf-page rounded-sm shadow-sm ring-1 ring-line"
      style={style}
      aria-label={`第 ${n} 页`}
    />
  );
}
