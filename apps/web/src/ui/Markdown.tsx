import { memo, useState, type ComponentProps } from "react";
import ReactMarkdown, { type Components, type ExtraProps } from "react-markdown";
import remarkGfm from "remark-gfm";

import { CodeBlock } from "./CodeBlock";
import { cx } from "./cx";
import { reveal } from "./reveal";

const PLUGINS = [remarkGfm];

function Link({ node: _node, children, ...props }: ComponentProps<"a"> & ExtraProps) {
  return (
    <a {...props} target="_blank" rel="noreferrer">
      {children}
    </a>
  );
}

function Fence({ node, children }: ComponentProps<"pre"> & ExtraProps) {
  const code = node?.children[0];
  if (code?.type !== "element") return <pre>{children}</pre>;
  const text = code.children[0]?.type === "text" ? code.children[0].value : "";
  const lang = /language-(\S+)/.exec(String(code.properties.className ?? ""))?.[1] ?? "";
  return <CodeBlock code={text.replace(/\n$/, "")} lang={lang} />;
}

const COMPONENTS: Components = { a: Link, pre: Fence };

/**
 * 解析 Markdown 是渲染消息里最费时的一步。回复输出时整个会话每秒重新渲染十几次，
 * 用 memo 让文字没变的消息直接跳过；所以 props 只收字符串和布尔值，不要加每次都新建的对象或函数。
 */
export const Markdown = memo(function Markdown({
  children,
  className,
  live = false,
}: {
  children: string;
  className?: string;
  /** 文字还在输出：新到的部分淡入。 */
  live?: boolean;
}) {
  // 每次变长后的长度，也就是新文字从哪里开始。
  const [cuts, setCuts] = useState<number[]>([]);
  if (live && children.length > (cuts.at(-1) ?? 0)) setCuts([...cuts, children.length]);
  return (
    <div className={cx("md", live && "md-live", className)}>
      <ReactMarkdown
        remarkPlugins={PLUGINS}
        rehypePlugins={live ? [[reveal, cuts]] : undefined}
        components={COMPONENTS}
      >
        {children}
      </ReactMarkdown>
    </div>
  );
});
