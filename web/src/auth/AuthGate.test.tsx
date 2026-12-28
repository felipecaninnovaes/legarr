import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { App } from "../App";
import { fakeApi, page } from "../fakeApi";

const heading = (name: string) =>
  screen.findByRole("heading", { level: 1, name });

function type(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

/** A server with one account, whose session the test can end. */
function server(session = false) {
  const state = { session, setup: false };
  const calls = fakeApi(({ url }) => {
    if (url === "/api/auth/login") state.session = true;
    else if (url === "/api/auth/logout") {
      state.session = false;
      return { status: 204 };
    }
    if (url.startsWith("/api/auth/")) {
      if (state.setup) return { body: { state: "setup" } };
      return {
        body: state.session
          ? { state: "authenticated", username: "ana" }
          : { state: "login" },
      };
    }
    return state.session
      ? page([])
      : { status: 401, body: { error: "login required" } };
  });
  return { state, calls };
}

function open(path: string) {
  window.history.replaceState(null, "", path);
  render(<App />);
}

describe("AuthGate", () => {
  afterEach(() => vi.useRealTimers());

  it("CA21: asks for the login and then shows the page asked for", async () => {
    const { calls } = server();
    open("/activity/history");
    await heading("Entrar");
    await waitFor(() => expect(document.title).toBe("Entrar - legarr"));
    expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
    expect(calls.map((c) => c.url)).toEqual(["/api/auth/status"]);
    type("Usuário", "ana");
    type("Senha", "correct horse");
    fireEvent.click(screen.getByRole("button", { name: "Entrar" }));
    await heading("Histórico");
    expect(window.location.pathname).toBe("/activity/history");
  });

  it("CA21: a session that ends leads to the login and stops the polling", async () => {
    vi.useFakeTimers();
    const { state, calls } = server(true);
    open("/activity/queue");
    await act(() => vi.advanceTimersByTimeAsync(100));
    expect(screen.getByText("Nenhuma tradução na fila.")).toBeInTheDocument();
    state.session = false;
    await act(() => vi.advanceTimersByTimeAsync(5_000));
    expect(
      screen.getByRole("heading", { level: 1, name: "Entrar" }),
    ).toBeInTheDocument();
    const before = calls.length;
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(calls.length).toBe(before);
  });

  it("shows the first access if the account was reset meanwhile", async () => {
    const { state } = server(true);
    open("/activity/queue");
    await screen.findByText("Nenhuma tradução na fila.");
    state.session = false;
    state.setup = true;
    fireEvent(document, new Event("visibilitychange")); // polls now
    await heading("Criar a conta");
  });

  it("CA23: Sair, on any page, leads to the login", async () => {
    const { calls } = server(true);
    open("/nope");
    await heading("Página não encontrada");
    fireEvent.click(screen.getByRole("button", { name: "Sair" }));
    await heading("Entrar");
    expect(calls).toContainEqual({ method: "POST", url: "/api/auth/logout" });
  });

  it("stays in and says why if Sair fails", async () => {
    fakeApi(({ url }) => {
      if (url === "/api/auth/logout") throw new TypeError("fetch failed");
      return url === "/api/auth/status"
        ? { body: { state: "authenticated", username: "ana" } }
        : page([]);
    });
    open("/nope");
    fireEvent.click(await screen.findByRole("button", { name: "Sair" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Não foi possível conectar ao legarr.",
    );
    await heading("Página não encontrada");
  });

  it("offers to try again when legarr cannot be reached", async () => {
    let up = false;
    fakeApi(() => {
      if (!up) throw new TypeError("fetch failed");
      return { body: { state: "login" } };
    });
    open("/");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Não foi possível conectar ao legarr.",
    );
    up = true;
    fireEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    await heading("Entrar");
  });

  it("explains LEGARR_ALLOWED_HOSTS when the Host is unknown", async () => {
    fakeApi(() => ({
      status: 403,
      body: { error: "unknown Host: add the name you use to reach legarr" },
    }));
    open("/");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "LEGARR_ALLOWED_HOSTS",
    );
    expect(screen.queryByLabelText("Senha")).not.toBeInTheDocument();
  });

  it("does not keep asking when a proxy answers 401 to everything", async () => {
    vi.useFakeTimers();
    let expired = false;
    const calls = fakeApi(({ url }) => {
      if (expired) return { status: 401, body: {} };
      return url === "/api/auth/status"
        ? { body: { state: "authenticated", username: "ana" } }
        : page([]);
    });
    open("/activity/queue");
    await act(() => vi.advanceTimersByTimeAsync(100));
    expired = true; // the session of the proxy, not of legarr
    const before = calls.length;
    await act(() => vi.advanceTimersByTimeAsync(5_000));
    // One poll and one question about the state.
    expect(calls.length - before).toBeLessThanOrEqual(2);
    expect(screen.getByRole("alert")).toHaveTextContent("HTTP 401");
    expect(
      screen.getByRole("button", { name: "Tentar de novo" }),
    ).toBeInTheDocument();
  });

  it("an open login notices that the account was reset", async () => {
    let reset = false;
    fakeApi(({ url }) => {
      if (url === "/api/auth/login")
        return { status: 401, body: { error: "wrong username or password" } };
      return { body: { state: reset ? "setup" : "login" } };
    });
    open("/");
    await heading("Entrar");
    reset = true;
    type("Usuário", "ana");
    type("Senha", "correct horse");
    fireEvent.click(screen.getByRole("button", { name: "Entrar" }));
    await heading("Criar a conta");
  });
});
