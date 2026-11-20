/** Something the agent looked at during a reply, which can be opened in the side panel. */
export interface Source {
  /** Unique per conversation: the tool call that produced it. */
  key: string;
  conversationId: string;
  toolCallId: string;
  kind: "doc" | "chat" | "search";
  title: string;
  meta: string;
  /** Where it lives in Feishu, when there is a link. */
  url?: string;
  /** What the UI already has (may be cut short); the full text is fetched when opened. */
  excerpt: string;
}

/** The parts of a tool call this module needs (a timeline tool item fits). */
export interface ToolCall {
  id: string;
  name: string;
  args: any;
  done: boolean;
  ok?: boolean;
  output?: string;
}
