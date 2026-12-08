import { api } from "@/lib/api";

export async function logout() {
  await api("/api/auth/logout", { method: "POST", body: {} }).catch(() => {});
  // signedout 参数用于阻止登录页自动跳转 SSO，避免刚退出就立即被重新登录。
  location.href = "/login?signedout=1";
}

/** 登录后跳转的目标路径：在 /login 上取 ?next=，否则回到触发登录的当前页；仅允许站内相对路径。 */
export function nextPath(): string {
  if (location.pathname !== "/login") return location.pathname + location.search;
  const n = new URLSearchParams(location.search).get("next") ?? "/";
  return n.startsWith("/") && !n.startsWith("//") && !n.startsWith("/\\") ? n : "/";
}

/** 必须整页跳转：目标路径可能是服务端路由（如连接器授权链接），同时确保重新拉取登录态。 */
export function enter(to: string) {
  location.href = to;
}
