import { QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { queryClient } from "@/lib/query";
import { ConfirmHost, ToastHost, TooltipProvider } from "@/ui";

/** App-wide hosts: server data (TanStack Query), tooltip timing, toasts, confirmation dialogs. */
export function Providers({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        {children}
        <ToastHost />
        <ConfirmHost />
      </TooltipProvider>
    </QueryClientProvider>
  );
}
