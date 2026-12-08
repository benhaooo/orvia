import type { Source, ToolCall } from "./types";

export function sourceOf(t: ToolCall, conversationId: string): Source | null {
  if (!t.done || t.ok === false || !t.output) return null;
  const base = { key: `${conversationId}:${t.id}`, conversationId, toolCallId: t.id, excerpt: t.output };
  const a = t.args ?? {};

  if (t.sources?.length) {
    const hits = t.sources.map((s) => ({ title: s.title, meta: "", url: s.url ?? "", summary: s.snippet ?? "" }));
    return { ...base, kind: "search", title: t.label ?? "查询结果", meta: `${hits.length} 个结果`, hits };
  }

  switch (t.name) {
    case "read_doc": {
      const title = t.output.split("\n").find((l) => l.trim())?.trim().slice(0, 80) ?? "飞书文档";
      return { ...base, kind: "doc", title, meta: "飞书文档", url: a.url };
    }
    case "read_chat": {
      // "群「test」，11月16日共 11 条消息：…" / "群「test」11月17日（今天）没有消息。"
      const head = t.output.split("\n")[0];
      const m = head.match(/^(.+?」|和机器人的单聊|当前群聊)[，,]?\s*(.*?)[：:。]?$/);
      return { ...base, kind: "chat", title: m?.[1] ?? "聊天记录", meta: m?.[2] || "聊天记录" };
    }
    case "search_docs": {
      const n = (t.output.match(/^\d+\. /gm) ?? []).length;
      const title = a.query ? `搜索「${a.query}」` : a.mine ? "我创建的文档" : "最近的文档";
      return { ...base, kind: "search", title, meta: n ? `${n} 个结果` : "没有结果" };
    }
    default:
      return null;
  }
}

export interface ChatLine {
  time: string;
  name: string;
  text: string;
}

/** Lines of read_chat output: "[11/16 17:25] 名字：内容". */
export function parseChat(text: string): { head: string; lines: ChatLine[] } {
  const [head, ...rest] = text.split("\n");
  const lines: ChatLine[] = [];
  for (const l of rest) {
    const m = l.match(/^\[(.+?)\] (.+?)：(.*)$/);
    if (m) lines.push({ time: m[1], name: m[2], text: m[3] });
    else if (lines.length) lines[lines.length - 1].text += "\n" + l;
  }
  return { head, lines };
}

export interface SearchHit {
  title: string;
  meta: string;
  url: string;
  summary: string;
}

/** Results of search_docs: "1. 标题（类型，所有者 X，更新于 …）\n   url\n   摘要". */
export function parseSearch(text: string): SearchHit[] {
  const hits: SearchHit[] = [];
  for (const block of text.split(/\n(?=\d+\. )/)) {
    const [first, url = "", ...summary] = block.split("\n").map((l) => l.trim());
    const m = first?.match(/^\d+\. (.*?)(?:（(.*)）)?$/);
    if (m) hits.push({ title: m[1], meta: m[2] ?? "", url, summary: summary.join(" ") });
  }
  return hits;
}
