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
  ) {
    super(message);
  }
}

async function request<T>(
  method: string,
  path: string,
  options: RequestInit = {},
): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api/translations${path}`, { ...options, method });
  } catch {
    throw new ApiError("Não foi possível conectar ao legarr.", 0);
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
    );
  }
  return body as T;
}

const at = (id: string) => `/${encodeURIComponent(id)}`;

export const api = {
  list: (state: "active" | "finished", page: number, signal?: AbortSignal) =>
    request<JobPage>(
      "GET",
      `?state=${state}&page=${page}&page_size=${PAGE_SIZE}`,
      { signal },
    ),
  translate: (path: string) =>
    request<Job>("POST", "", {
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ path }),
    }),
  cancel: (id: string) => request<Job>("POST", `${at(id)}/cancel`),
  retry: (id: string) => request<Job>("POST", `${at(id)}/retry`),
  remove: (id: string) => request<void>("DELETE", at(id)),
  clearHistory: () => request<{ deleted: number }>("DELETE", ""),
};
