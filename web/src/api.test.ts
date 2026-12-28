import { ApiError, api, onUnauthorized } from "./api";
import { fakeApi, job, page } from "./fakeApi";
import { errorMessage } from "./messages";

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

  it("calls the authentication routes", async () => {
    const calls = fakeApi(() => ({ body: {} }));
    await api.authStatus();
    await api.setup("ana", "p");
    await api.login("ana", "p");
    await api.logout();
    await api.logoutAll();
    await api.changeAccount({ current_password: "p", username: "bia" });
    await api.apiKey();
    await api.renewApiKey();
    const account = { username: "ana", password: "p" };
    expect(calls).toEqual([
      { method: "GET", url: "/api/auth/status" },
      { method: "POST", url: "/api/auth/setup", body: account },
      { method: "POST", url: "/api/auth/login", body: account },
      { method: "POST", url: "/api/auth/logout" },
      { method: "POST", url: "/api/auth/logout-all" },
      {
        method: "PUT",
        url: "/api/auth/account",
        body: { current_password: "p", username: "bia" },
      },
      { method: "GET", url: "/api/auth/api-key" },
      { method: "POST", url: "/api/auth/api-key/renew" },
    ]);
  });

  it("tells when the session is over, but not on a wrong password", async () => {
    fakeApi(() => ({ status: 401, body: { error: "login required" } }));
    const listener = vi.fn();
    const stop = onUnauthorized(listener);
    await failure(api.login("ana", "wrong"));
    expect(listener).not.toHaveBeenCalled();
    await failure(api.list("active", 1));
    expect(listener).toHaveBeenCalledTimes(1);
    stop();
    await failure(api.list("active", 1));
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("CA22: tells how long to wait after too many wrong passwords", async () => {
    fakeApi(() => ({
      status: 429,
      headers: { "Retry-After": "42" },
      body: { error: "too many wrong passwords: try again later" },
    }));
    const e = await failure(api.login("ana", "p"));
    expect(e.retryAfter).toBe(42);
    expect(errorMessage(e)).toBe(
      "Muitas senhas erradas. Tente de novo em 42 segundos.",
    );
  });

  it.each([
    "wrong username or password",
    "wrong current password",
    "login required",
    "an account already exists",
    "the account can only be created from the local network",
    "invalid account: username must have 1 to 64 characters and no spaces at the ends",
    "invalid account: password must have 8 to 128 characters",
    "invalid account: nothing to change",
  ])("has a text in pt-BR for %j", (message) => {
    expect(errorMessage(new ApiError(message, 400))).not.toContain(message);
  });
});
