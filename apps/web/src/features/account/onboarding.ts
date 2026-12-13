import { useEffect } from "react";

import { navigate } from "@/app/router";

import { useProfile } from "./api";

const key = (userId: string) => `orvia:link-later:${userId}`;

export function linkLater(userId: string) {
  try {
    localStorage.setItem(key(userId), "1");
  } catch {
    /* 写入失败时忽略，下次再提示 */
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
 * 引导未关联飞书的成员先进入个人页完成关联（每次页面加载仅跳转一次，直到用户选择“以后再说”）：
 * 若未关联就先在飞书里给机器人发消息，系统会将其视为另一个新成员，直到关联后才会合并账号。
 */
export function useLinkFirst(userId: string, path: string) {
  const { data } = useProfile();
  const go =
    !!data &&
    data.feishu.available &&
    !data.feishu.linked &&
    !skippedLink(userId) &&
    path !== "/me" &&
    !sent;
  useEffect(() => {
    if (!go) return;
    sent = true;
    navigate("/me", { replace: true });
  }, [go]);
}
