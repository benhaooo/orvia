import { api } from "@/lib/api";

export async function logout() {
  await api("/api/auth/logout", { method: "POST", body: {} }).catch(() => {});
  // signedout keeps the login page from going straight back to single sign-on, which would sign them in again.
  location.href = "/login?signedout=1";
}

/** Where to go after signing in: ?next= on /login, else the page that asked for sign-in. Same-site paths only. */
export function nextPath(): string {
  if (location.pathname !== "/login") return location.pathname + location.search;
  const n = new URLSearchParams(location.search).get("next") ?? "/";
  return n.startsWith("/") && !n.startsWith("//") && !n.startsWith("/\\") ? n : "/";
}

/** A full page load: next may be a server route (a connector's authorization link), and it refetches who is signed in. */
export function enter(to: string) {
  location.href = to;
}
