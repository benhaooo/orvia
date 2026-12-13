import { useEffect, useState } from "react";

import { cx } from "./cx";
import type * as Highlight from "./highlight";

const EXT: Record<string, string> = {
  py: "python",
  js: "javascript",
  mjs: "javascript",
  cjs: "javascript",
  jsx: "javascript",
  ts: "typescript",
  tsx: "typescript",
  sh: "bash",
  bash: "bash",
  zsh: "bash",
  json: "json",
  yaml: "yaml",
  yml: "yaml",
  xml: "xml",
  xsd: "xml",
  html: "xml",
  svg: "xml",
  cs: "csharp",
  csx: "csharp",
  csproj: "xml",
  props: "xml",
  css: "css",
  sql: "sql",
  go: "go",
  toml: "ini",
  ini: "ini",
  cfg: "ini",
  md: "markdown",
  diff: "diff",
  patch: "diff",
};

export function langOf(path: string): string {
  const base = path.split("/").pop() ?? "";
  if (base === "Dockerfile" || base.endsWith(".sh")) return "bash";
  return EXT[base.split(".").pop()?.toLowerCase() ?? ""] ?? "";
}

const ALIAS: Record<string, string> = {
  py: "python",
  js: "javascript",
  ts: "typescript",
  sh: "bash",
  shell: "bash",
  console: "bash",
  yml: "yaml",
  html: "xml",
  cs: "csharp",
  "c#": "csharp",
};

let loading: Promise<typeof Highlight> | null = null;

export function useHighlight(code: string, lang: string): string | null {
  // 高亮结果只属于算出它的那段代码；代码或语言变了，在新结果出来之前显示纯文本。
  const [done, setDone] = useState<{ code: string; name: string; html: string | null } | null>(
    null,
  );
  const name = ALIAS[lang] ?? lang;
  useEffect(() => {
    if (!name || code.length > 300_000) return;
    let live = true;
    loading ??= import("./highlight");
    void loading.then((m) => live && setDone({ code, name, html: m.highlight(code, name) }));
    return () => {
      live = false;
    };
  }, [code, name]);
  return done?.code === code && done.name === name ? done.html : null;
}

export function Code({
  code,
  lang,
  className,
}: {
  code: string;
  lang: string;
  className?: string;
}) {
  const html = useHighlight(code, lang);
  return html ? (
    <pre className={cx("hljs", className)}>
      <code dangerouslySetInnerHTML={{ __html: html }} />
    </pre>
  ) : (
    <pre className={cx("hljs", className)}>
      <code>{code}</code>
    </pre>
  );
}

export function FencedCode({ className, code }: { className?: string; code: string }) {
  const lang = /language-([\w#+-]+)/.exec(className ?? "")?.[1] ?? "";
  const text = code.replace(/\n$/, "");
  const html = useHighlight(text, lang);
  return html ? (
    <code className={className} dangerouslySetInnerHTML={{ __html: html }} />
  ) : (
    <code className={className}>{code}</code>
  );
}
