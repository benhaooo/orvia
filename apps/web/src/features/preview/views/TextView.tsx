import { useState, type ReactNode } from "react";

import { Markdown, Segmented } from "@/ui";

import { usePreviewText } from "../api";
import { Notice, Scroll, Waiting, type ViewerProps } from "./common";

export function TextView({ id }: ViewerProps) {
  return <TextFile id={id}>{(text) => <Raw text={text} />}</TextFile>;
}

export function MarkdownView({ id }: ViewerProps) {
  return <TextFile id={id}>{(text) => <MarkdownText text={text} />}</TextFile>;
}

function TextFile({ id, children }: { id: string; children: (text: string) => ReactNode }) {
  const { data, error } = usePreviewText(id);
  return (
    <Scroll>
      {error ? (
        <Notice tone="bad">读取失败</Notice>
      ) : data === undefined ? (
        <Waiting text="正在读取…" />
      ) : (
        children(data)
      )}
    </Scroll>
  );
}

function MarkdownText({ text }: { text: string }) {
  const [source, setSource] = useState(false);
  return (
    <>
      <div className="mb-3 flex justify-end">
        <Segmented
          aria-label="显示方式"
          value={source ? "source" : "rendered"}
          options={[
            { value: "rendered", label: "排版" },
            { value: "source", label: "源码" },
          ]}
          onChange={(v) => setSource(v === "source")}
        />
      </div>
      {source ? (
        <Raw text={text} />
      ) : (
        <Markdown highlight className="mx-auto max-w-3xl rounded-lg bg-panel px-6 py-5 shadow-sm">
          {text}
        </Markdown>
      )}
    </>
  );
}

function Raw({ text }: { text: string }) {
  return (
    <pre className="font-mono text-[12.5px] leading-relaxed break-words whitespace-pre-wrap">
      {text}
    </pre>
  );
}
