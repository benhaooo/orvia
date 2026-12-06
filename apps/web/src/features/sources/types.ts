export interface Source {
  key: string;
  conversationId: string;
  toolCallId: string;
  kind: "doc" | "chat" | "search";
  title: string;
  meta: string;
  url?: string;
  excerpt: string;
}

export interface ToolCall {
  id: string;
  name: string;
  args: any;
  done: boolean;
  ok?: boolean;
  output?: string;
}
