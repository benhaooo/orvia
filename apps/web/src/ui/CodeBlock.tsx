import { useDeferredValue } from "react";

import { useHighlight } from "./Code";
import { CopyButton } from "./CopyButton";

const LABEL: Record<string, string> = {
  bash: "Shell",
  c: "C",
  cpp: "C++",
  csharp: "C#",
  css: "CSS",
  diff: "Diff",
  dockerfile: "Dockerfile",
  go: "Go",
  html: "HTML",
  ini: "INI",
  java: "Java",
  javascript: "JavaScript",
  js: "JavaScript",
  json: "JSON",
  jsx: "JSX",
  markdown: "Markdown",
  md: "Markdown",
  nginx: "Nginx",
  php: "PHP",
  powershell: "PowerShell",
  py: "Python",
  python: "Python",
  rust: "Rust",
  sh: "Shell",
  shell: "Shell",
  sql: "SQL",
  toml: "TOML",
  ts: "TypeScript",
  tsx: "TSX",
  typescript: "TypeScript",
  xml: "XML",
  yaml: "YAML",
  yml: "YAML",
  zsh: "Shell",
  // 模型给没有语言的内容标的名字，不用告诉员工。
  plain: "",
  plaintext: "",
  text: "",
  txt: "",
};

/** Markdown 里的代码块：上面一行是语言名和复制按钮。样式在 markdown.css 的 `.code-block`。 */
export function CodeBlock({ code, lang }: { code: string; lang: string }) {
  // 边输出边显示时代码不断变长，上色让位给打字和滚动；没算完时先显示上一次上好色的内容。
  const text = useDeferredValue(code);
  const html = useHighlight(text, lang);
  return (
    <div className="code-block">
      <div className="flex h-9 items-center justify-between pr-1.5 pl-4 text-[12.5px] text-faint">
        <span>{LABEL[lang.toLowerCase()] ?? lang}</span>
        <CopyButton value={code} label="复制代码" className="h-7 w-7" />
      </div>
      <pre>{html ? <code dangerouslySetInnerHTML={{ __html: html }} /> : <code>{text}</code>}</pre>
    </div>
  );
}
