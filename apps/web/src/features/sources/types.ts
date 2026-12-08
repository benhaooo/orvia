export interface Source {
  key: string;
  conversationId: string;
  toolCallId: string;
  kind: "doc" | "chat" | "search";
  title: string;
  meta: string;
  url?: string;
  excerpt: string;
  /** Hits a connector sent with its result; otherwise search results are read from the text. */
  hits?: { title: string; meta: string; url: string; summary: string }[];
}

export interface ToolCall {
  id: string;
  name: string;
  args: any;
  done: boolean;
  ok?: boolean;
  output?: string;
  sources?: { title: string; url?: string; snippet?: string }[];
  label?: string;
}
