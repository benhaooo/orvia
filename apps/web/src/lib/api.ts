// HTTP client for the Orvia API: same-origin, JSON in and out, errors carry the server's message.

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

/** `cache` is the browser cache mode, e.g. "no-cache" to always check a kept copy with the server. */
export async function api<T>(path: string, init: { method?: string; body?: unknown; cache?: RequestCache } = {}): Promise<T> {
  const res = await fetch(path, {
    cache: init.cache,
    method: init.method ?? (init.body !== undefined ? "POST" : "GET"),
    headers: init.body !== undefined ? { "content-type": "application/json" } : undefined,
    body: init.body !== undefined ? JSON.stringify(init.body) : undefined,
    credentials: "same-origin",
  });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    const msg = Array.isArray(body.message) ? body.message.join("，") : body.message;
    throw new ApiError(res.status, msg || `请求失败（${res.status}）`);
  }
  return res.json() as Promise<T>;
}
