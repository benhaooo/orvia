import { useEffect, useState } from "react";
import { cx } from "./cx";

const EXT: Record<string, string> = {
  py: "python", js: "javascript", mjs: "javascript", cjs: "javascript", jsx: "javascript", ts: "typescript", tsx: "typescript",
  sh: "bash", bash: "bash", zsh: "bash", json: "json", yaml: "yaml", yml: "yaml", xml: "xml", xsd: "xml", html: "xml", svg: "xml",
  cs: "csharp", csx: "csharp", csproj: "xml", props: "xml", css: "css", sql: "sql", go: "go", toml: "ini", ini: "ini", cfg: "ini",
  md: "markdown", diff: "diff", patch: "diff",
};

export function langOf(path: string): string {
  const base = path.split("/").pop() ?? "";
  if (base === "Dockerfile" || base.endsWith(".sh")) return "bash";
  return EXT[base.split(".").pop()?.toLowerCase() ?? ""] ?? "";
}

const ALIAS: Record<string, string> = { py: "python", js: "javascript", ts: "typescript", sh: "bash", shell: "bash", console: "bash", yml: "yaml", html: "xml", cs: "csharp", "c#": "csharp" };

let loading: Promise<typeof import("./highlight")> | null = null;

export function useHighlight(code: string, lang: string): string | null {
  const [html, setHtml] = useState<string | null>(null);
  const name = ALIAS[lang] ?? lang;
  useEffect(() => {
    setHtml(null);
    if (!name || code.length > 300_000) return;
    let live = true;
    loading ??= import("./highlight");
    void loading.then((m) => live && setHtml(m.highlight(code, name)));
    return () => {
      live = false;
    };
  }, [code, name]);
  return html;
}

export function Code({ code, lang, className }: { code: string; lang: string; className?: string }) {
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

export function FencedCode({ className, children }: { className?: string; children?: React.ReactNode }) {
  const lang = /language-([\w#+-]+)/.exec(className ?? "")?.[1] ?? "";
  const text = String(children ?? "").replace(/\n$/, "");
  const html = useHighlight(text, lang);
  return html ? <code className={className} dangerouslySetInnerHTML={{ __html: html }} /> : <code className={className}>{children}</code>;
}
