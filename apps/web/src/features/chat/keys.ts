// Query keys of the chat side's server data (kept apart from api.ts so the store can use them too).

export const chatKeys = {
  agents: ["agents"] as const,
  conversations: ["conversations"] as const,
  files: (conversationId: string) => ["conversation-files", conversationId] as const,
};
