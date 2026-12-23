import { useEffect, useMemo, useState } from "react";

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
  zsh: "bash",
  c: "cpp",
  yml: "yaml",
  html: "xml",
  cs: "csharp",
  "c#": "csharp",
};

let loaded: typeof Highlight | null = null;
let loading: Promise<void> | null = null;

/** 返回上好色的 HTML；高亮程序第一次用到时才下载，下载完之前和不认识的语言返回 null。 */
export function useHighlight(code: string, lang: string): string | null {
  const name = ALIAS[lang.toLowerCase()] ?? lang.toLowerCase();
  const wanted = !!name && code.length <= 300_000;
  const [ready, setReady] = useState(loaded !== null);
  useEffect(() => {
    if (!wanted || ready) return;
    let live = true;
    loading ??= import("./highlight").then((m) => {
      loaded = m;
    });
    void loading.then(() => live && setReady(true));
    return () => {
      live = false;
    };
  }, [wanted, ready]);
  // 下载好以后在渲染时直接算，不放进 effect：否则代码每变长一次都会先闪一下没上色的样子。
  return useMemo(
    () => (wanted && ready && loaded ? loaded.highlight(code, name) : null),
    [wanted, ready, code, name],
  );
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
