import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { FencedCode } from "./Code";
import { cx } from "./cx";

/** Markdown with tables and links that open in a new tab; `highlight` colours fenced code that names its language. */
export function Markdown({ children, className, highlight }: { children: string; className?: string; highlight?: boolean }) {
  return (
    <div className={cx("md", className)}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          a: (p) => <a {...p} target="_blank" rel="noreferrer" />,
          ...(highlight && { code: ({ className: c, children: kids }) => (/language-/.test(c ?? "") ? <FencedCode className={c}>{kids}</FencedCode> : <code className={c}>{kids}</code>) }),
        }}
      >
        {children}
      </ReactMarkdown>
    </div>
  );
}
