export type Status =
  "queued" | "running" | "done" | "skipped" | "failed" | "canceled";

/** A translation, as GET /api/translations/{id} answers it. */
export type Job = {
  id: string;
  status: Status;
  path: string;
  reason?: string;
  output?: string;
  source?: {
    language: string;
    kind: "external" | "embedded";
    file?: string;
    track?: number;
  };
  translated_cues?: number;
  total_cues?: number;
  created_at: string;
  finished_at: string | null;
  trigger?: {
    instance: string;
    event: string;
    series_id?: number;
    movie_id?: number;
  };
  rescan?: { status: "pending" | "ok" | "failed"; reason?: string };
};

export type JobPage = {
  page: number;
  page_size: number;
  total: number;
  items: Job[];
};

export const PAGE_SIZE = 50;

export class ApiError extends Error {
  constructor(
    message: string,
    /** The HTTP status, or 0 if legarr could not be reached. */
    readonly status: number,
    /** Settings to fill in config.yaml; only while legarr is unconfigured. */
    readonly missing?: string[],
    /** Seconds to wait after too many wrong passwords. */
    readonly retryAfter?: number,
  ) {
    super(message);
  }
}

/** What the UI has to show: the first access, the login or the pages. */
export type AuthStatus = {
  state: "setup" | "login" | "authenticated";
  username?: string;
};

export type AccountChange = {
  current_password: string;
  username?: string;
  password?: string;
};

const unauthorized = new Set<() => void>();

/** Calls listener when legarr answers that the session is over. */
export function onUnauthorized(listener: () => void): () => void {
  unauthorized.add(listener);
  return () => unauthorized.delete(listener);
}

const LOGIN = "/auth/login";
const STATUS = "/auth/status";

async function request<T>(
  method: string,
  path: string,
  options: RequestInit = {},
): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api${path}`, { ...options, method });
  } catch {
    throw new ApiError("Não foi possível conectar ao legarr.", 0);
  }
  // The login answers 401 to a wrong password, not to a lost session. The
  // status never does, but a proxy with its own login may: the listeners ask
  // for the status, so telling them would never end.
  if (res.status === 401 && path !== LOGIN && path !== STATUS) {
    for (const listener of unauthorized) listener();
  }
  if (res.status === 204) return undefined as T;
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    // A proxy's error page, for example.
    throw new ApiError(
      `Resposta inesperada do servidor (HTTP ${res.status}).`,
      res.status,
    );
  }
  if (!res.ok) {
    const { error, missing } = body as { error?: string; missing?: string[] };
    throw new ApiError(
      error ?? `Erro do servidor (HTTP ${res.status}).`,
      res.status,
      missing,
      Number(res.headers.get("Retry-After")) || undefined,
    );
  }
  return body as T;
}

const json = (body: unknown): RequestInit => ({
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify(body),
});

const jobs = "/translations";
const at = (id: string) => `${jobs}/${encodeURIComponent(id)}`;

export const api = {
  list: (state: "active" | "finished", page: number, signal?: AbortSignal) =>
    request<JobPage>(
      "GET",
      `${jobs}?state=${state}&page=${page}&page_size=${PAGE_SIZE}`,
      { signal },
    ),
  translate: (path: string) => request<Job>("POST", jobs, json({ path })),
  cancel: (id: string) => request<Job>("POST", `${at(id)}/cancel`),
  retry: (id: string) => request<Job>("POST", `${at(id)}/retry`),
  remove: (id: string) => request<void>("DELETE", at(id)),
  clearHistory: () => request<{ deleted: number }>("DELETE", jobs),

  authStatus: () => request<AuthStatus>("GET", STATUS),
  setup: (username: string, password: string) =>
    request<AuthStatus>("POST", "/auth/setup", json({ username, password })),
  login: (username: string, password: string) =>
    request<AuthStatus>("POST", LOGIN, json({ username, password })),
  logout: () => request<void>("POST", "/auth/logout"),
  logoutAll: () => request<void>("POST", "/auth/logout-all"),
  changeAccount: (change: AccountChange) =>
    request<AuthStatus>("PUT", "/auth/account", json(change)),
  apiKey: () => request<{ api_key: string }>("GET", "/auth/api-key"),
  renewApiKey: () =>
    request<{ api_key: string }>("POST", "/auth/api-key/renew"),
};
