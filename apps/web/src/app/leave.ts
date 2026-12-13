import { useEffect } from "react";

import { confirmDialog } from "@/ui";

import { setLeaveGuard } from "./router";

export function useLeaveGuard(dirty: boolean) {
  useEffect(() => {
    if (!dirty) return;
    setLeaveGuard(confirmLeave);
    const onUnload = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", onUnload);
    return () => {
      setLeaveGuard(null);
      window.removeEventListener("beforeunload", onUnload);
    };
  }, [dirty]);
}

export const confirmLeave = () =>
  confirmDialog({
    title: "放弃未保存的修改？",
    body: "离开后，刚才的修改不会保存。",
    confirmLabel: "放弃修改",
    danger: true,
  });
