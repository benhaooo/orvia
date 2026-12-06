import { useEffect, useRef, useState, type CSSProperties } from "react";
import { GlobalWorkerOptions, TextLayer, getDocument, type PDFDocumentProxy, type RenderTask } from "pdfjs-dist";
import workerUrl from "pdfjs-dist/build/pdf.worker.min.mjs?url";
import { Spinner } from "@/ui/icons";
import "./pdf.css";

GlobalWorkerOptions.workerSrc = workerUrl;

const ZOOMS = [0.5, 0.75, 1, 1.25, 1.5, 2, 3];
// Browsers refuse much larger canvases (iOS Safari: about 16.7 million pixels); a huge page is drawn less sharply.
const MAX_PIXELS = 16_000_000;

type Size = { w: number; h: number };

/** A PDF fitted to the width, each page drawn when it scrolls into view, with text that can be selected and found. */
export default function PdfView({ url }: { url: string }) {
  const box = useRef<HTMLDivElement>(null);
  const [doc, setDoc] = useState<PDFDocumentProxy | null>(null);
  const [sizes, setSizes] = useState<Size[]>([]);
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
        const out: Size[] = [];
        for (let i = 1; i <= d.numPages; i++) {
          const v = (await d.getPage(i)).getViewport({ scale: 1 });
          out.push({ w: v.width, h: v.height });
        }
        if (live) {
          setSizes(out);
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

  // Fitted to the width, but not blown up past 2.5× or shrunk below half (a wide sheet scrolls sideways instead).
  const scaleOf = (s: Size) => Math.min(Math.max(width / s.w, 0.5), 2.5) * zoom;
  const step = (d: number) => setZoom((z) => ZOOMS[Math.min(Math.max(ZOOMS.indexOf(z) + d, 0), ZOOMS.length - 1)]);

  return (
    <div>
      {doc && (
        <div className="sticky top-0 z-10 -mx-5 -mt-4 mb-4 flex items-center justify-between border-b border-line bg-panel/95 px-5 py-2 text-xs text-muted backdrop-blur">
          <span>共 {doc.numPages} 页</span>
          <div className="flex items-center gap-1">
            <ZoomButton label="缩小" disabled={zoom === ZOOMS[0]} onClick={() => step(-1)}>
              −
            </ZoomButton>
            <button type="button" className="w-12 rounded-md py-1 text-center hover:bg-hover" onClick={() => setZoom(1)} title="适应宽度">
              {Math.round(zoom * 100)}%
            </button>
            <ZoomButton label="放大" disabled={zoom === ZOOMS[ZOOMS.length - 1]} onClick={() => step(1)}>
              +
            </ZoomButton>
          </div>
        </div>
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
          sizes.map((s, i) => <Page key={i} doc={doc} n={i + 1} size={s} scale={scaleOf(s)} />)
        )}
      </div>
    </div>
  );
}

function ZoomButton({ label, disabled, onClick, children }: { label: string; disabled: boolean; onClick: () => void; children: string }) {
  return (
    <button type="button" aria-label={label} title={label} disabled={disabled} onClick={onClick} className="h-7 w-7 rounded-md text-base leading-none hover:bg-hover disabled:opacity-40">
      {children}
    </button>
  );
}

/** One page: drawn once it comes into view, and again at a new scale. */
function Page({ doc, n, size, scale }: { doc: PDFDocumentProxy; n: number; size: Size; scale: number }) {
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
      const ratio = Math.min(window.devicePixelRatio || 1, Math.sqrt(MAX_PIXELS / (viewport.width * viewport.height)));
      const canvas = document.createElement("canvas");
      canvas.width = Math.floor(viewport.width * ratio);
      canvas.height = Math.floor(viewport.height * ratio);
      const layer = document.createElement("div");
      layer.className = "textLayer";
      task = page.render({ canvas, viewport, transform: ratio === 1 ? undefined : [ratio, 0, 0, ratio, 0, 0] });
      task.promise
        .then(() => {
          if (cancelled) return;
          el.replaceChildren(canvas, layer);
          text = new TextLayer({ textContentSource: page.streamTextContent(), container: layer, viewport });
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

  const style = { width: size.w * scale, height: size.h * scale, "--total-scale-factor": scale } as CSSProperties;
  return <div ref={ref} className="pdf-page rounded-sm shadow-sm ring-1 ring-line" style={style} aria-label={`第 ${n} 页`} />;
}
