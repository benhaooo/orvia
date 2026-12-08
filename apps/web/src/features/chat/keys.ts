// 对话模块服务端数据的 Query key（独立于 api.ts 存放，避免 store 引用产生循环依赖）

export const chatKeys = {
  agents: ["agents"] as const,
  conversations: ["conversations"] as const,
  files: (conversationId: string) => ["conversation-files", conversationId] as const,
};
