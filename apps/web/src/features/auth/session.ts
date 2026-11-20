import { api } from "@/lib/api";

export async function logout() {
  await api("/api/auth/logout", { method: "POST", body: {} }).catch(() => {});
  location.href = "/";
}
