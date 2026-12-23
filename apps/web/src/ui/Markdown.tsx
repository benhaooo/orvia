import { createCjkPlugin } from "@streamdown/cjk";
import { memo, useState, type ComponentProps } from "react";
import ReactMarkdown, { type Components, type ExtraProps } from "react-markdown";
import remarkGfm from "remark-gfm";

import { remarkCjkAutolink } from "./autolink";
import { CodeBlock } from "./CodeBlock";
import { cx } from "./cx";
import { reveal } from "./reveal";
import { closeUnfinished } from "./unfinished";

// 中文里单个波浪号表示范围（3~5 天，10~20 元），不当成删除线。
const TILDE = { singleTilde: false };
// 标准规则下，`**注意：**请` 这种挨着标点又紧跟汉字的 `**` 不算加粗。
const cjk = createCjkPlugin(TILDE);
const PLUGINS: ComponentProps<typeof ReactMarkdown>["remarkPlugins"] = [
  ...cjk.remarkPluginsBefore,
  [remarkGfm, TILDE],
  remarkCjkAutolink,
  ...cjk.remarkPluginsAfter,
];

function Link({ node: _node, href, children, ...props }: ComponentProps<"a"> & ExtraProps) {
  return (
    // 网址还没写完时是空的；空的 href 点了会再打开一次当前页面。
    <a {...props} href={href || undefined} target="_blank" rel="noreferrer">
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
  /** 文字还在输出：新到的部分淡入，末尾没写完的标记先补全。 */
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
        {live ? closeUnfinished(children) : children}
      </ReactMarkdown>
    </div>
  );
});
