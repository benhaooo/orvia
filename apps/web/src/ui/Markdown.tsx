import type { ComponentProps } from "react";
import ReactMarkdown, { type Components, type ExtraProps } from "react-markdown";
import remarkGfm from "remark-gfm";

import { FencedCode } from "./Code";
import { cx } from "./cx";

const PLUGINS = [remarkGfm];

function Link({ node: _node, children, ...props }: ComponentProps<"a"> & ExtraProps) {
  return (
    <a {...props} target="_blank" rel="noreferrer">
      {children}
    </a>
  );
}

function CodeSpan({ node: _node, className, children }: ComponentProps<"code"> & ExtraProps) {
  return /language-/.test(className ?? "") && typeof children === "string" ? (
    <FencedCode className={className} code={children} />
  ) : (
    <code className={className}>{children}</code>
  );
}

const PLAIN: Components = { a: Link };
const HIGHLIGHTED: Components = { a: Link, code: CodeSpan };

export function Markdown({
  children,
  className,
  highlight,
}: {
  children: string;
  className?: string;
  highlight?: boolean;
}) {
  return (
    <div className={cx("md", className)}>
      <ReactMarkdown remarkPlugins={PLUGINS} components={highlight ? HIGHLIGHTED : PLAIN}>
        {children}
      </ReactMarkdown>
    </div>
  );
}
