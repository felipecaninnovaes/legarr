import { ApiError, api } from "./api";
import { fakeApi, job, page } from "./fakeApi";

const failure = (promise: Promise<unknown>) =>
  promise.then(
    () => {
      throw new Error("the call succeeded");
    },
    (e: unknown) => e as ApiError,
  );

describe("api", () => {
  it("calls the documented routes", async () => {
    const calls = fakeApi(({ method, url }) => {
      if (method === "GET") return page([job()], { total: 60 });
      if (method === "DELETE")
        return url.endsWith("/j1") ? { status: 204 } : { body: { deleted: 3 } };
      return { status: 202, body: job() };
    });
    expect((await api.list("finished", 2)).total).toBe(60);
    expect((await api.translate("/tv/a b.mkv")).id).toBe("j1");
    await api.cancel("j1");
    await api.retry("j1");
    await api.remove("j1");
    expect(await api.clearHistory()).toEqual({ deleted: 3 });
    expect(calls).toEqual([
      {
        method: "GET",
        url: "/api/translations?state=finished&page=2&page_size=50",
      },
      {
        method: "POST",
        url: "/api/translations",
        body: { path: "/tv/a b.mkv" },
      },
      { method: "POST", url: "/api/translations/j1/cancel" },
      { method: "POST", url: "/api/translations/j1/retry" },
      { method: "DELETE", url: "/api/translations/j1" },
      { method: "DELETE", url: "/api/translations" },
    ]);
  });

  it("reports what is missing on a 503", async () => {
    fakeApi(() => ({
      status: 503,
      body: { error: "not configured", missing: ["media_roots"] },
    }));
    const e = await failure(api.list("active", 1));
    expect(e).toBeInstanceOf(ApiError);
    expect(e).toMatchObject({ status: 503, missing: ["media_roots"] });
  });

  it("carries the error message of the API", async () => {
    fakeApi(() => ({
      status: 400,
      body: { error: "invalid path: file not found" },
    }));
    expect(await failure(api.translate("/x"))).toMatchObject({
      status: 400,
      message: "invalid path: file not found",
    });
  });

  it.each([502, 200])("survives a %i that is not JSON", async (status) => {
    vi.stubGlobal(
      "fetch",
      async () => new Response("<html>proxy</html>", { status }),
    );
    const e = await failure(api.list("active", 1));
    expect(e).toBeInstanceOf(ApiError);
    expect(e.message).toContain(String(status));
  });

  it("reports a network failure", async () => {
    fakeApi(() => {
      throw new TypeError("fetch failed");
    });
    expect(await failure(api.list("active", 1))).toMatchObject({
      status: 0,
      message: "Não foi possível conectar ao legarr.",
    });
  });
});
