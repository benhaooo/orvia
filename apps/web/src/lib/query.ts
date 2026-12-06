import { QueryClient } from "@tanstack/react-query";
import { ApiError } from "./api";

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Data counts as fresh for half a minute: switching pages within that shows it at once without refetching.
      staleTime: 30_000,
      refetchOnWindowFocus: false,
      // Retry network and server errors once; a 4xx answer won't change by asking again.
      retry: (count, e) => count < 1 && !(e instanceof ApiError && e.status < 500),
    },
  },
});
