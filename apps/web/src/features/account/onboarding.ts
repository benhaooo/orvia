import { useEffect } from "react";
import { navigate } from "@/app/router";
import { useProfile } from "./api";

const key = (userId: string) => `orvia:link-later:${userId}`;

export function linkLater(userId: string) {
  try {
    localStorage.setItem(key(userId), "1");
  } catch {
    /* asked again next time */
  }
}

export function skippedLink(userId: string) {
  try {
    return localStorage.getItem(key(userId)) === "1";
  } catch {
    return false;
  }
}

let sent = false;

/**
 * Sends someone who hasn't linked their Feishu account to their page first, once per page load and until they
 * choose "later": messaging the bot before linking makes them a second member, merged only when they link.
 */
export function useLinkFirst(userId: string, path: string) {
  const { data } = useProfile();
  const go = !!data && data.feishu.available && !data.feishu.linked && !skippedLink(userId) && path !== "/me" && !sent;
  useEffect(() => {
    if (!go) return;
    sent = true;
    navigate("/me", { replace: true });
  }, [go]);
}
