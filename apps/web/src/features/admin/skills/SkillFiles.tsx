import { useMemo, useState } from "react";

import {
  Code,
  Dialog,
  Empty,
  Failed,
  Loading,
  Markdown,
  Segmented,
  Tooltip,
  cx,
  langOf,
} from "@/ui";
import { ChevronDown, Doc, FileAny, Folder } from "@/ui/icons";

import { useSkillFile } from "../api";
import type { SkillDetail } from "../sandbox/types";

const size = (n: number) =>
  n < 1024
    ? `${n} B`
    : n < 1 << 20
      ? `${(n / 1024).toFixed(1)} KB`
      : `${(n / (1 << 20)).toFixed(1)} MB`;

interface Node {
  name: string;
  path: string;
  size: number;
  children?: Node[];
}

function treeOf(files: { path: string; size: number }[]): Node[] {
  const root: Node = { name: "", path: "", size: 0, children: [] };
  for (const f of files) {
    const parts = f.path.split("/");
    let dir = root;
    parts.forEach((name, i) => {
      const path = parts.slice(0, i + 1).join("/");
      if (i === parts.length - 1) {
        dir.children!.push({ name, path, size: f.size });
        return;
      }
      let next = dir.children!.find((c) => c.children && c.name === name);
      if (!next) {
        next = { name, path, size: 0, children: [] };
        dir.children!.push(next);
      }
      next.size += f.size;
      dir = next;
    });
  }
  const sort = (list: Node[]) => {
    list.sort((a, b) =>
      a.name === "SKILL.md"
        ? -1
        : b.name === "SKILL.md"
          ? 1
          : !!b.children === !!a.children
            ? a.name.localeCompare(b.name)
            : a.children
              ? -1
              : 1,
    );
    list.forEach((n) => n.children && sort(n.children));
  };
  sort(root.children!);
  return root.children!;
}

export function SkillFiles({
  d,
  open,
  onClose,
}: {
  d: SkillDetail;
  open: boolean;
  onClose: () => void;
}) {
  const tree = useMemo(() => treeOf(d.fileList), [d.fileList]);
  const first = d.fileList.find((f) => f.path === "SKILL.md")?.path ?? d.fileList[0]?.path ?? null;
  const [chosen, setPath] = useState<string | null>(first);
  // 技能更新或切换导致当前选中文件不存在时，回退到默认首文件。
  const path = chosen && d.fileList.some((f) => f.path === chosen) ? chosen : first;
  const [opened, setOpened] = useState<Set<string>>(
    () => new Set(tree.filter((n) => n.children).map((n) => n.path)),
  );
  const toggle = (p: string) =>
    setOpened((s) => (s.has(p) ? new Set([...s].filter((x) => x !== p)) : new Set([...s, p])));

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      width="w-[min(1100px,calc(100vw-32px))]"
      title={<span className="font-mono">{d.name}</span>}
      description={`智能体读到的原始说明和文件 · ${d.fileList.length} 个文件，${size(d.size)}`}
    >
      <div className="grid h-[min(640px,68vh)] grid-rows-[minmax(96px,32%)_minmax(0,1fr)] overflow-hidden rounded-xl border border-line md:grid-cols-[300px_minmax(0,1fr)] md:grid-rows-1">
        <div className="min-h-0 overflow-y-auto border-b border-line py-1.5 md:border-r md:border-b-0">
          <Tree
            nodes={tree}
            depth={0}
            current={path}
            opened={opened}
            onFile={setPath}
            onFolder={toggle}
          />
        </div>
        <div className="min-h-0 min-w-0">
          {path ? <Viewer key={path} skill={d.name} path={path} /> : <Empty>没有文件</Empty>}
        </div>
      </div>
    </Dialog>
  );
}

function Tree({
  nodes,
  depth,
  current,
  opened,
  onFile,
  onFolder,
}: {
  nodes: Node[];
  depth: number;
  current: string | null;
  opened: Set<string>;
  onFile: (p: string) => void;
  onFolder: (p: string) => void;
}) {
  return (
    <ul>
      {nodes.map((n) => {
        const open = !!n.children && opened.has(n.path);
        return (
          <li key={n.path}>
            <Tooltip content={n.path} side="right">
              <button
                type="button"
                aria-expanded={n.children ? open : undefined}
                aria-current={n.path === current ? "true" : undefined}
                onClick={() => (n.children ? onFolder(n.path) : onFile(n.path))}
                style={{ paddingLeft: 10 + depth * 14 }}
                className={cx(
                  "flex w-full items-center gap-1.5 py-[5px] pr-3 text-left text-[12.5px] outline-none focus-visible:bg-hover",
                  n.path === current
                    ? "bg-hover font-medium text-fg"
                    : "text-fg/85 hover:bg-hover/60",
                )}
              >
                {n.children ? (
                  <>
                    <ChevronDown
                      className={cx(
                        "h-3.5 w-3.5 shrink-0 text-faint transition-transform",
                        !open && "-rotate-90",
                      )}
                    />
                    <Folder className="h-3.5 w-3.5 shrink-0 text-muted" />
                  </>
                ) : (
                  <>
                    <span className="w-3.5 shrink-0" />
                    {n.name.endsWith(".md") ? (
                      <Doc className="h-3.5 w-3.5 shrink-0 text-muted" />
                    ) : (
                      <FileAny className="h-3.5 w-3.5 shrink-0 text-faint" />
                    )}
                  </>
                )}
                <span className="min-w-0 flex-1 truncate font-mono">{n.name}</span>
                {!n.children && (
                  <span className="shrink-0 text-[10.5px] text-faint">{size(n.size)}</span>
                )}
              </button>
            </Tooltip>
            {open && (
              <Tree
                nodes={n.children!}
                depth={depth + 1}
                current={current}
                opened={opened}
                onFile={onFile}
                onFolder={onFolder}
              />
            )}
          </li>
        );
      })}
    </ul>
  );
}

const body = (md: string) => md.replace(/^---\n[\s\S]*?\n---\n?/, "").trim();

function Viewer({ skill, path }: { skill: string; path: string }) {
  const { data: f, isLoading, error, refetch } = useSkillFile(skill, path);
  const md = path.toLowerCase().endsWith(".md");
  const [mode, setMode] = useState<"render" | "source">("render");
  return (
    <div className="flex h-full flex-col">
      <div className="flex h-11 shrink-0 items-center gap-3 border-b border-line px-4">
        <span className="min-w-0 flex-1 truncate font-mono text-[12.5px] text-muted">{path}</span>
        {f && <span className="shrink-0 text-xs text-faint">{size(f.size)}</span>}
        {md && f?.text && (
          <Segmented<"render" | "source">
            value={mode}
            onChange={setMode}
            options={[
              { value: "render", label: "预览" },
              { value: "source", label: "源码" },
            ]}
          />
        )}
      </div>
      <div className="min-h-0 flex-1 overflow-auto">
        {error && !f ? (
          <Failed error={error} onRetry={() => void refetch()} />
        ) : isLoading || !f ? (
          <Loading />
        ) : f.binary ? (
          <Empty>二进制文件，不能在这里查看</Empty>
        ) : !f.text && f.size > 0 ? (
          <Empty>文件太大，不能在这里查看</Empty>
        ) : md && mode === "render" ? (
          <Markdown highlight className="px-6 py-5 text-[13.5px]">
            {body(f.text)}
          </Markdown>
        ) : (
          <Code
            code={f.text}
            lang={langOf(path)}
            className="px-4 py-3 font-mono text-[12px] leading-relaxed whitespace-pre"
          />
        )}
      </div>
    </div>
  );
}
