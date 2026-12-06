import { lazy, Suspense, useEffect, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { fmtTime } from "@/lib/format";
import { Badge, Dialog, IconButton, Markdown, Segmented, Sheet, cx, toast } from "@/ui";
import { CloudUp, Doc, Download, Eye, FileAny, FileImage, FileSheet, FileSlides, Spinner } from "@/ui/icons";
import { chatKeys } from "../keys";
import type { LiveOutput } from "../timeline";
import type { ConversationFile, DeliveredFile } from "../types";

export const fileUrl = (id: string, inline = false) => `/api/files/${id}${inline ? "?inline=1" : ""}`;

// pdf.js is large: loaded the first time a PDF preview opens.
const PdfView = lazy(() => import("./PdfView"));

export function fileSize(n: number) {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${Math.round(n / (1 << 10))} KB`;
  return `${n} B`;
}

const ext = (name: string) => name.slice(name.lastIndexOf(".") + 1).toLowerCase();
const PAGED = new Set(["ppt", "pptx", "doc", "docx", "xls", "xlsx", "pdf", "odp", "odt", "ods", "rtf"]);
const IMAGE = new Set(["png", "jpg", "jpeg", "gif", "webp"]);
const TEXT = new Set(["txt", "md", "csv", "json", "log", "py", "js", "ts", "html", "xml", "yaml", "yml", "sql", "sh"]);
/** Files the web can show without downloading. */
export const canPreview = (name: string) => PAGED.has(ext(name)) || IMAGE.has(ext(name)) || TEXT.has(ext(name));

function FileIcon({ name, className = "h-5 w-5" }: { name: string; className?: string }) {
  const e = ext(name);
  if (["ppt", "pptx", "key", "odp"].includes(e)) return <FileSlides className={cx(className, "text-[#d24726]")} />;
  if (["xls", "xlsx", "csv", "ods"].includes(e)) return <FileSheet className={cx(className, "text-[#1d6f42]")} />;
  if (["doc", "docx", "pdf", "md", "txt", "odt", "rtf"].includes(e)) return <Doc className={cx(className, e === "pdf" ? "text-[#c8372d]" : "text-[#2b579a]")} />;
  if (IMAGE.has(e) || e === "svg") return <FileImage className={cx(className, "text-accent")} />;
  return <FileAny className={cx(className, "text-muted")} />;
}

/** Saves a file to the person's own Feishu drive; asks them to authorize first when needed. */
function useSaveToFeishu() {
  return useMutation({
    mutationFn: (id: string) => api<{ url?: string; authUrl?: string; reason?: string }>(`/api/files/${id}/save-to-feishu`, { body: {} }),
    onSuccess: (r) => {
      if (r.authUrl) {
        toast(`${r.reason ?? "需要先授权"}，授权后再点一次`, "info");
        window.open(r.authUrl, "_blank", "noopener");
        return;
      }
      toast("已存到你的飞书云空间");
      if (r.url) window.open(r.url, "_blank", "noopener");
    },
    onError: (e) => toast((e as Error).message, "error"),
  });
}

/** Buttons for one file: preview, save to Feishu, download. */
function FileActions({ id, name, onPreview }: { id: string; name: string; onPreview: () => void }) {
  const save = useSaveToFeishu();
  return (
    <span className="flex shrink-0 items-center">
      {canPreview(name) && (
        <IconButton label="预览" className="h-8 w-8" onClick={onPreview}>
          <Eye className="h-4 w-4" />
        </IconButton>
      )}
      <IconButton label="存到飞书云空间" className="h-8 w-8" disabled={save.isPending} onClick={() => save.mutate(id)}>
        {save.isPending ? <Spinner className="h-4 w-4" /> : <CloudUp className="h-4 w-4" />}
      </IconButton>
      <a href={fileUrl(id)} download={name} aria-label={`下载 ${name}`} className="grid h-8 w-8 place-items-center rounded-lg text-muted hover:bg-hover hover:text-fg">
        <Download className="h-4 w-4" />
      </a>
    </span>
  );
}

/** The files delivered with a reply: one card each; click to preview. */
export function DeliveredFiles({ files }: { files: DeliveredFile[] }) {
  const [open, setOpen] = useState<DeliveredFile | null>(null);
  return (
    <>
      <div className="grid gap-2 sm:grid-cols-2">
        {files.map((f) => (
          <div key={f.id} className="flex items-center gap-3 rounded-xl border border-line bg-panel py-2.5 pr-1.5 pl-3.5 transition-colors hover:border-line-strong">
            <button type="button" className="flex min-w-0 flex-1 items-center gap-3 text-left" onClick={() => (canPreview(f.name) ? setOpen(f) : window.open(fileUrl(f.id)))}>
              <span className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-sunken">
                <FileIcon name={f.name} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[14px] font-medium">{f.name}</span>
                <span className="block text-[12px] text-faint">
                  {fileSize(f.size)}
                  {f.version > 1 && ` · 第 ${f.version} 版`}
                </span>
              </span>
            </button>
            <FileActions id={f.id} name={f.name} onPreview={() => setOpen(f)} />
          </div>
        ))}
      </div>
      <PreviewDialog file={open} onClose={() => setOpen(null)} />
    </>
  );
}

/** A file shown in place: Office files and PDFs as a PDF, the picture itself, Markdown laid out, or the text. */
export function PreviewDialog({ file, onClose }: { file: { id: string; name: string } | null; onClose: () => void }) {
  return (
    <Dialog open={!!file} onOpenChange={(o) => !o && onClose()} title={file?.name ?? ""} width="w-[min(980px,calc(100vw-32px))]">
      {file && (
        <div className="-mx-5 max-h-[78vh] overflow-y-auto border-t border-line bg-sunken/50 px-5 py-4">
          <PreviewBody id={file.id} name={file.name} />
        </div>
      )}
    </Dialog>
  );
}

function PreviewBody({ id, name }: { id: string; name: string }) {
  const e = ext(name);
  if (IMAGE.has(e)) return <img src={fileUrl(id, true)} alt={name} className="mx-auto max-w-full rounded-lg shadow-sm" />;
  if (e === "md") return <TextPreview id={id} markdown />;
  if (TEXT.has(e)) return <TextPreview id={id} />;
  return <PdfPreview id={id} />;
}

function TextPreview({ id, markdown }: { id: string; markdown?: boolean }) {
  const [text, setText] = useState<string | null>(null);
  const [source, setSource] = useState(false);
  useEffect(() => {
    let live = true;
    fetch(fileUrl(id))
      .then((r) => r.text())
      .then((t) => live && setText(t.length > 200_000 ? t.slice(0, 200_000) + "\n…" : t))
      .catch(() => live && setText("读取失败"));
    return () => {
      live = false;
    };
  }, [id]);
  if (text === null) return <Waiting text="正在读取…" />;
  const raw = <pre className="font-mono text-[12.5px] leading-relaxed whitespace-pre-wrap break-words">{text}</pre>;
  if (!markdown) return raw;
  return (
    <div>
      <div className="mb-3 flex justify-end">
        <Segmented
          aria-label="显示方式"
          value={source ? "source" : "rendered"}
          options={[
            { value: "rendered", label: "排版" },
            { value: "source", label: "源码" },
          ]}
          onChange={(v) => setSource(v === "source")}
        />
      </div>
      {source ? raw : <Markdown highlight className="mx-auto max-w-3xl rounded-lg bg-panel px-6 py-5 shadow-sm">{text}</Markdown>}
    </div>
  );
}

/** Office files are converted to a PDF by a background job; while it runs, ask again every two seconds, for up to
 * five minutes. A PDF is shown as it is. */
function PdfPreview({ id }: { id: string }) {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setLate(true), 5 * 60_000);
    return () => clearTimeout(t);
  }, [id]);
  const { data, error, isLoading } = useQuery({
    queryKey: ["file-preview", id],
    queryFn: () => api<{ ready: boolean; pending?: boolean; retry?: string }>(`/api/files/${id}/preview`),
    staleTime: Infinity,
    retry: false,
    refetchInterval: (q) => (q.state.data?.pending && !late ? 2000 : false),
  });
  if (isLoading) return <Waiting text="正在生成预览…" />;
  if (error) return <p className="py-16 text-center text-sm text-bad">{(error as Error).message}</p>;
  if (data?.pending) {
    if (late) return <p className="py-16 text-center text-sm text-faint">预览还没生成好，请稍后再打开，或下载后查看</p>;
    return <Waiting text={data.retry ? `上次转换没成功（${data.retry}），正在重试…` : "正在生成预览，通常十几秒…"} />;
  }
  if (!data?.ready) return <p className="py-16 text-center text-sm text-faint">这个文件没法预览，请下载后查看</p>;
  return (
    <Suspense fallback={<Waiting text="正在打开…" />}>
      <PdfView url={`/api/files/${id}/preview/pdf`} />
    </Suspense>
  );
}

function Waiting({ text }: { text: string }) {
  return (
    <div className="flex items-center justify-center gap-2 py-16 text-sm text-faint">
      <Spinner className="h-4 w-4" />
      {text}
    </div>
  );
}

export const useConversationFiles = (conversationId: string) =>
  useQuery({ queryKey: chatKeys.files(conversationId), queryFn: () => api<ConversationFile[]>(`/api/conversations/${conversationId}/files`) });

/** Every file of the conversation: what the agent is making right now, what it made, and what people sent it. */
export function FilesSheet({
  conversationId,
  live,
  open,
  onOpenChange,
}: {
  conversationId: string;
  live: LiveOutput[];
  open: boolean;
  onOpenChange: (o: boolean) => void;
}) {
  const { data: files = [], isLoading } = useConversationFiles(conversationId);
  const [preview, setPreview] = useState<{ id: string; name: string } | null>(null);
  const outputs = files.filter((f) => f.source === "output");
  const inputs = files.filter((f) => f.source === "input");
  return (
    <Sheet open={open} onOpenChange={onOpenChange} title="文件" description="智能体在这个对话里做的文件，以及发给它的附件">
      {isLoading ? null : files.length === 0 && live.length === 0 ? (
        <p className="py-10 text-center text-sm text-faint">还没有文件</p>
      ) : (
        <div className="space-y-7">
          {live.length > 0 && <LiveGroup files={live} />}
          {outputs.length > 0 && <Group title="成品" files={outputs} onPreview={setPreview} />}
          {inputs.length > 0 && <Group title="附件" files={inputs} onPreview={setPreview} />}
        </div>
      )}
      <PreviewDialog file={preview} onClose={() => setPreview(null)} />
    </Sheet>
  );
}

function LiveGroup({ files }: { files: LiveOutput[] }) {
  return (
    <section>
      <h3 className="mb-2 flex items-center gap-1.5 text-[12px] font-medium text-faint">
        <Spinner className="h-3 w-3" />
        正在制作（回复完成后可以下载）
      </h3>
      <ul className="divide-y divide-line rounded-xl border border-dashed border-line">
        {files.map((f) => (
          <li key={f.path} className="flex items-center gap-3 px-3.5 py-2.5">
            <FileIcon name={f.name} />
            <span className="min-w-0 flex-1 truncate text-[14px]">{f.name}</span>
            <span className="shrink-0 text-[12px] text-faint">{fileSize(f.size)}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Group({ title, files, onPreview }: { title: string; files: ConversationFile[]; onPreview: (f: { id: string; name: string }) => void }) {
  return (
    <section>
      <h3 className="mb-2 text-[12px] font-medium text-faint">{title}</h3>
      <ul className="divide-y divide-line rounded-xl border border-line">
        {files.map((f) => (
          <FileRow key={f.path} file={f} onPreview={onPreview} />
        ))}
      </ul>
    </section>
  );
}

function FileRow({ file, onPreview }: { file: ConversationFile; onPreview: (f: { id: string; name: string }) => void }) {
  const [expanded, setExpanded] = useState(false);
  const [latest, ...older] = file.versions;
  return (
    <li className="py-2.5 pr-1.5 pl-3.5">
      <div className="flex items-center gap-3">
        <FileIcon name={file.name} />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate text-[14px] font-medium">{file.name}</span>
            {file.source === "output" && !latest.delivered && <Badge>未交付</Badge>}
          </div>
          <div className="text-[12px] text-faint">
            {fileSize(latest.size)} · {fmtTime(latest.createdAt)}
            {older.length > 0 && (
              <button type="button" onClick={() => setExpanded((x) => !x)} className="ml-2 text-accent hover:underline">
                {expanded ? "收起" : `${older.length} 个旧版本`}
              </button>
            )}
          </div>
        </div>
        <FileActions id={latest.id} name={file.name} onPreview={() => onPreview({ id: latest.id, name: file.name })} />
      </div>
      {expanded && (
        <ul className="mt-2 space-y-1 pl-8">
          {older.map((v) => (
            <li key={v.id} className="flex items-center gap-2 text-[12.5px] text-muted">
              <span>第 {v.version} 版</span>
              <span className="text-faint">
                {fileSize(v.size)} · {fmtTime(v.createdAt)}
              </span>
              <span className="ml-auto flex gap-3 pr-2">
                {canPreview(file.name) && (
                  <button type="button" className="text-accent hover:underline" onClick={() => onPreview({ id: v.id, name: file.name })}>
                    预览
                  </button>
                )}
                <a href={fileUrl(v.id)} download={file.name} className="text-accent hover:underline">
                  下载
                </a>
              </span>
            </li>
          ))}
        </ul>
      )}
    </li>
  );
}
