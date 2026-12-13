import { QueryClient } from "@tanstack/react-query";

import { ApiError } from "./api";

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // 数据在 30 秒内视为新鲜，期间切页直接复用缓存，不重复请求。
      staleTime: 30_000,
      refetchOnWindowFocus: false,
      // 网络或服务端异常重试一次；4xx 错误重试无意义，直接失败。
      retry: (count, e) => count < 1 && !(e instanceof ApiError && e.status < 500),
    },
  },
});
