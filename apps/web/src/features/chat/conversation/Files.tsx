import { useState } from "react";

import { useProfile } from "@/features/account";
import { fileTab, usePanel } from "@/features/panel";
import { fileUrl, type PreviewKind } from "@/features/preview";
import { fmtTime } from "@/lib/format";
import { Badge, IconButton, Sheet, cx } from "@/ui";
import {
  CloudUp,
  Doc,
  Download,
  Eye,
  FileAny,
  FileImage,
  FileSheet,
  FileSlides,
  Spinner,
} from "@/ui/icons";

import { useConversationFiles, useSaveToFeishu } from "../api";
import type { ConversationFile, DeliveredFile, LiveOutput } from "../types";

export function fileSize(n: number) {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${Math.round(n / (1 << 10))} KB`;
  return `${n} B`;
}

const canPreview = (kind: PreviewKind) => kind !== "none";

function openPreview(id: string, name: string, title?: string) {
  usePanel.getState().show(fileTab({ id, name }, title));
}

const ext = (name: string) => name.slice(name.lastIndexOf(".") + 1).toLowerCase();

function FileIcon({ name, className = "h-5 w-5" }: { name: string; className?: string }) {
  const e = ext(name);
  if (["ppt", "pptx", "key", "odp"].includes(e))
    return <FileSlides className={cx(className, "text-[#d24726]")} />;
  if (["xls", "xlsx", "csv", "ods"].includes(e))
    return <FileSheet className={cx(className, "text-[#1d6f42]")} />;
  if (["doc", "docx", "pdf", "md", "txt", "odt", "rtf"].includes(e))
    return <Doc className={cx(className, e === "pdf" ? "text-[#c8372d]" : "text-[#2b579a]")} />;
  if (["png", "jpg", "jpeg", "gif", "webp", "svg"].includes(e))
    return <FileImage className={cx(className, "text-accent")} />;
  return <FileAny className={cx(className, "text-muted")} />;
}

function FileActions({
  id,
  name,
  preview,
  onPreview,
}: {
  id: string;
  name: string;
  preview: PreviewKind;
  onPreview: () => void;
}) {
  const save = useSaveToFeishu();
  const { data: profile } = useProfile();
  // 仅当管理员开启了存至飞书云盘且当前用户已绑定飞书时展示
  const canSave = !!profile?.feishu.saveToDrive && profile.feishu.linked;
  return (
    <span className="flex shrink-0 items-center">
      {canPreview(preview) && (
        <IconButton label="预览" className="h-8 w-8" onClick={onPreview}>
          <Eye className="h-4 w-4" />
        </IconButton>
      )}
      {canSave && (
        <IconButton
          label="存到飞书云空间"
          className="h-8 w-8"
          disabled={save.isPending}
          onClick={() => save.mutate(id)}
        >
          {save.isPending ? <Spinner className="h-4 w-4" /> : <CloudUp className="h-4 w-4" />}
        </IconButton>
      )}
      <a
        href={fileUrl(id)}
        download={name}
        aria-label={`下载 ${name}`}
        className="grid h-8 w-8 place-items-center rounded-lg text-muted hover:bg-hover hover:text-fg"
      >
        <Download className="h-4 w-4" />
      </a>
    </span>
  );
}

export function DeliveredFiles({ files }: { files: DeliveredFile[] }) {
  return (
    // 不写明一列的话，列宽由最长的文件名决定，会把聊天区撑开。
    <div className="grid grid-cols-1 gap-2 @2xl:grid-cols-2">
      {files.map((f) => (
        <div
          key={f.id}
          className="flex items-center gap-3 rounded-xl border border-line bg-panel py-2.5 pr-1.5 pl-3.5 transition-colors hover:border-line-strong"
        >
          <button
            type="button"
            className="flex min-w-0 flex-1 items-center gap-3 text-left"
            onClick={() =>
              canPreview(f.preview) ? openPreview(f.id, f.name) : window.open(fileUrl(f.id))
            }
          >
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
          <FileActions
            id={f.id}
            name={f.name}
            preview={f.preview}
            onPreview={() => openPreview(f.id, f.name)}
          />
        </div>
      ))}
    </div>
  );
}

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
  const outputs = files.filter((f) => f.source === "output");
  const inputs = files.filter((f) => f.source === "input");
  // 侧滑面板会盖住右侧的预览面板，打开预览时先把它收起来
  const preview = (id: string, name: string, title?: string) => {
    onOpenChange(false);
    openPreview(id, name, title);
  };
  return (
    <Sheet
      open={open}
      onOpenChange={onOpenChange}
      title="文件"
      description="智能体在这个对话里做的文件，以及发给它的附件"
    >
      {isLoading ? null : files.length === 0 && live.length === 0 ? (
        <p className="py-10 text-center text-sm text-faint">还没有文件</p>
      ) : (
        <div className="space-y-7">
          {live.length > 0 && <LiveGroup files={live} />}
          {outputs.length > 0 && <Group title="成品" files={outputs} onPreview={preview} />}
          {inputs.length > 0 && <Group title="附件" files={inputs} onPreview={preview} />}
        </div>
      )}
    </Sheet>
  );
}

type OnPreview = (id: string, name: string, title?: string) => void;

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

function Group({
  title,
  files,
  onPreview,
}: {
  title: string;
  files: ConversationFile[];
  onPreview: OnPreview;
}) {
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

function FileRow({ file, onPreview }: { file: ConversationFile; onPreview: OnPreview }) {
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
              <button
                type="button"
                onClick={() => setExpanded((x) => !x)}
                className="ml-2 text-accent hover:underline"
              >
                {expanded ? "收起" : `${older.length} 个旧版本`}
              </button>
            )}
          </div>
        </div>
        <FileActions
          id={latest.id}
          name={file.name}
          preview={file.preview}
          onPreview={() => onPreview(latest.id, file.name)}
        />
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
                {canPreview(file.preview) && (
                  <button
                    type="button"
                    className="text-accent hover:underline"
                    onClick={() => onPreview(v.id, file.name, `${file.name}（第 ${v.version} 版）`)}
                  >
                    预览
                  </button>
                )}
                <a
                  href={fileUrl(v.id)}
                  download={file.name}
                  className="text-accent hover:underline"
                >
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
