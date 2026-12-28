import { vi } from "vitest";
import type { Job, JobPage } from "./api";

type Reply = {
  status?: number;
  body?: unknown;
  headers?: Record<string, string>;
};
type Call = { method: string; url: string; body?: unknown };

/**
 * Replaces fetch in a test. handle answers each call; throwing is a network
 * failure. Returns the calls made so far.
 */
export function fakeApi(
  handle: (call: Call) => Reply | Promise<Reply>,
): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal("fetch", async (url: string, init: RequestInit = {}) => {
    const call: Call = { method: init.method ?? "GET", url };
    if (typeof init.body === "string") call.body = JSON.parse(init.body);
    calls.push(call);
    const { status = 200, body, headers } = await handle(call);
    return new Response(body === undefined ? null : JSON.stringify(body), {
      status,
      headers,
    });
  });
  return calls;
}

export function job(fields: Partial<Job> = {}): Job {
  return {
    id: "j1",
    status: "queued",
    path: "/tv/Show/a.mkv",
    created_at: "2026-12-28T10:00:00Z",
    finished_at: null,
    ...fields,
  };
}

export function page(items: Job[], fields: Partial<JobPage> = {}): Reply {
  return {
    body: { page: 1, page_size: 50, total: items.length, items, ...fields },
  };
}
