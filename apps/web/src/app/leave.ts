import { useEffect } from "react";
import { confirmDialog } from "@/ui";
import { setLeaveGuard } from "./router";

/** Asks before leaving the page (in the app, or reloading / closing the tab) while there are unsaved edits. */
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

/** The question asked before unsaved edits are dropped. */
export const confirmLeave = () =>
  confirmDialog({ title: "放弃未保存的修改？", body: "离开后，刚才的修改不会保存。", confirmLabel: "放弃修改", danger: true });
