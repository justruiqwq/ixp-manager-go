// API client for the IXP Manager Go backend.
//
// Authentication is a cookie session; mutating requests carry the CSRF token
// (Laravel's X-CSRF-TOKEN header) which we fetch once per session from
// /api/v4/csrf-token.

export class ApiError extends Error {
  status: number;
  body: unknown;
  constructor(status: number, message: string, body?: unknown) {
    super(message);
    this.status = status;
    this.body = body;
  }
}

let csrfToken: string | null = null;
let csrfPromise: Promise<string | null> | null = null;

export async function getCsrfToken(): Promise<string | null> {
  if (csrfToken) return csrfToken;
  if (!csrfPromise) {
    csrfPromise = fetch("/api/v4/csrf-token", { credentials: "include" })
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => (d?.token as string) ?? null)
      .catch(() => null)
      .finally(() => {
        // Keep the token; forget the promise so a later retry can refresh it.
        csrfPromise = null;
      });
  }
  return csrfPromise;
}

export function resetCsrfToken() {
  csrfToken = null;
}

type Options = Omit<RequestInit, "body"> & { body?: unknown; query?: Record<string, string | number | boolean | undefined | null> };

export async function api<T = unknown>(path: string, opts: Options = {}): Promise<T> {
  const url = new URL(path, window.location.origin);
  if (opts.query) {
    for (const [k, v] of Object.entries(opts.query)) {
      if (v !== undefined && v !== null && v !== "") url.searchParams.set(k, String(v));
    }
  }
  const init: RequestInit = { credentials: "include", ...(opts as RequestInit) };
  const method = (init.method ?? "GET").toUpperCase();
  if (init.body !== undefined && !(init.body instanceof FormData)) {
    init.headers = { "Content-Type": "application/json", ...(init.headers as Record<string, string>) };
    init.body = JSON.stringify(init.body);
  }
  if (method !== "GET" && method !== "HEAD") {
    const token = await getCsrfToken();
    if (token) {
      csrfToken = token;
      init.headers = { ...(init.headers as Record<string, string>), "X-CSRF-TOKEN": token };
    }
  }
  let resp: Response;
  try {
    resp = await fetch(url.toString(), init);
  } catch (e) {
    throw new ApiError(0, "Network error: could not reach the server", e);
  }
  if (resp.status === 419) {
    // Token mismatch: refresh once and retry.
    resetCsrfToken();
    if (!opts.headers || !((opts.headers as Record<string, string>)["X-Retried"])) {
      return api<T>(path, { ...opts, headers: { ...(opts.headers as Record<string, string>), "X-Retried": "1" } });
    }
  }
  const text = await resp.text();
  let body: unknown = null;
  if (text) {
    try {
      body = JSON.parse(text);
  } catch {
      body = text;
    }
  }
  if (!resp.ok) {
    const msg =
      (typeof body === "object" && body !== null && "message" in body && String((body as { message: unknown }).message)) ||
      (typeof body === "string" && body) ||
      resp.statusText;
    throw new ApiError(resp.status, msg, body);
  }
  return body as T;
}

export const get = <T = unknown>(path: string, query?: Options["query"]) => api<T>(path, { query });
export const post = <T = unknown>(path: string, body?: unknown) => api<T>(path, { method: "POST", body });
export const put = <T = unknown>(path: string, body?: unknown) => api<T>(path, { method: "PUT", body });
export const del = <T = unknown>(path: string) => api<T>(path, { method: "DELETE" });

/** Build a grapher image URL. */
export function graphUrl(
  type: string,
  params: Record<string, string | number | undefined>,
): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries({ period: "day", type: "png", category: "bits", protocol: "all", ...params })) {
    if (v !== undefined) q.set(k, String(v));
  }
  return `/grapher/${type}?${q.toString()}`;
}
