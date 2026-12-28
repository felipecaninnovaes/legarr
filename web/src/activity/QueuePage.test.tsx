import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import type { Job } from "../api";
import { fakeApi, job, page } from "../fakeApi";
import { QueuePage } from "./QueuePage";

const running = job({
  id: "r1",
  status: "running",
  path: "/tv/Show/running.mkv",
  translated_cues: 50,
  total_cues: 120,
  trigger: { instance: "sonarr-tv", event: "Download", series_id: 42 },
});
const queued = job({ id: "q1", path: "/tv/Show/queued.mkv" });

const row = async (name: string) =>
  (await screen.findByText(name)).closest("tr") as HTMLElement;

describe("QueuePage", () => {
  it("CA24: shows each job, with the progress of the running one", async () => {
    fakeApi(() => page([running, queued]));
    render(<QueuePage />);
    const first = within(await row("running.mkv"));
    expect(first.getByText("Traduzindo")).toBeInTheDocument();
    expect(first.getByText("sonarr-tv")).toBeInTheDocument();
    expect(first.getByText("50/120")).toBeInTheDocument();
    const progress = first.getByRole("progressbar", {
      name: "Progresso de running.mkv",
    });
    expect(progress).toHaveAttribute("value", "50");
    expect(progress).toHaveAttribute("max", "120");
    const second = within(await row("queued.mkv"));
    expect(second.getByText("Na fila")).toBeInTheDocument();
    expect(second.getByText("Manual")).toBeInTheDocument();
    expect(second.queryByRole("progressbar")).not.toBeInTheDocument();
    expect(
      screen.getByRole("table", { name: "Fila de traduções" }),
    ).toBeInTheDocument();
  });

  it("CA24: cancels a job and refreshes the list at once", async () => {
    let jobs = [running, queued];
    const calls = fakeApi(({ method }) => {
      if (method === "GET") return page(jobs);
      jobs = [running];
      return { body: { ...queued, status: "canceled" } };
    });
    render(<QueuePage />);
    const button = await screen.findByRole("button", {
      name: "Cancelar queued.mkv",
    });
    button.focus();
    fireEvent.click(button);
    await waitFor(() =>
      expect(screen.queryByText("queued.mkv")).not.toBeInTheDocument(),
    );
    expect(calls.map((c) => `${c.method} ${c.url}`)).toEqual([
      expect.stringContaining("GET"),
      "POST /api/translations/q1/cancel",
      expect.stringContaining("GET"),
    ]);
    // The button that had the focus is gone; the keyboard stays on the page.
    await waitFor(() => expect(screen.getByRole("main")).toHaveFocus());
  });

  it("shows that a running job is being canceled", async () => {
    fakeApi(({ method }) =>
      method === "GET" ? page([running]) : { status: 202, body: running },
    );
    render(<QueuePage />);
    fireEvent.click(
      await screen.findByRole("button", { name: "Cancelar running.mkv" }),
    );
    expect(await screen.findByText("Cancelando…")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Cancelar running.mkv" }),
    ).toBeDisabled();
  });

  it("shows why an action failed", async () => {
    fakeApi(({ method }) =>
      method === "GET"
        ? page([queued])
        : { status: 409, body: { error: "translation has already finished" } },
    );
    render(<QueuePage />);
    fireEvent.click(
      await screen.findByRole("button", { name: "Cancelar queued.mkv" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "A tradução já terminou.",
    );
  });

  it("CA30: loading, then the empty list", async () => {
    let answer: (jobs: Job[]) => void = () => {};
    fakeApi(
      () => new Promise((resolve) => (answer = (jobs) => resolve(page(jobs)))),
    );
    render(<QueuePage />);
    expect(screen.getByText("Carregando…")).toBeInTheDocument();
    await act(async () => answer([]));
    expect(
      await screen.findByText("Nenhuma tradução na fila."),
    ).toBeInTheDocument();
    expect(screen.queryByText("Carregando…")).not.toBeInTheDocument();
  });

  it("CA30: keeps the last data when the connection fails", async () => {
    vi.useFakeTimers();
    try {
      let down = false;
      fakeApi(() => {
        if (down) throw new TypeError("fetch failed");
        return page([queued]);
      });
      render(<QueuePage />);
      await act(() => vi.advanceTimersByTimeAsync(0));
      down = true;
      await act(() => vi.advanceTimersByTimeAsync(5000));
      expect(screen.getByRole("alert")).toHaveTextContent(
        "Não foi possível conectar ao legarr.",
      );
      expect(screen.getByText("queued.mkv")).toBeInTheDocument();
      down = false;
      await act(() => vi.advanceTimersByTimeAsync(5000));
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("CA30: lists the settings that are missing", async () => {
    fakeApi(() => ({
      status: 503,
      body: { error: "x", missing: ["translator.model", "media_roots"] },
    }));
    render(<QueuePage />);
    expect(
      await screen.findByText("O legarr ainda não está configurado"),
    ).toBeInTheDocument();
    expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(
      ["translator.model", "media_roots"],
    );
  });

  it("pages through a long queue", async () => {
    const calls = fakeApi(({ url }) =>
      url.includes("page=2")
        ? page([queued], { page: 2, total: 51 })
        : page([running], { total: 51 }),
    );
    render(<QueuePage />);
    const pager = within(
      await screen.findByRole("navigation", { name: "Paginação" }),
    );
    expect(pager.getByText("Página 1 de 2 (51 no total)")).toBeInTheDocument();
    expect(pager.getByRole("button", { name: "Anterior" })).toBeDisabled();
    fireEvent.click(pager.getByRole("button", { name: "Próxima" }));
    expect(await screen.findByText("queued.mkv")).toBeInTheDocument();
    expect(calls.at(-1)?.url).toContain("state=active&page=2");
    expect(pager.getByRole("button", { name: "Próxima" })).toBeDisabled();
  });

  // legarr may go down before it saves the cancel, and run the job again.
  it("offers to cancel again when the job does not stop", async () => {
    vi.useFakeTimers();
    try {
      fakeApi(({ method }) =>
        method === "GET" ? page([running]) : { status: 202, body: running },
      );
      render(<QueuePage />);
      await act(() => vi.advanceTimersByTimeAsync(0));
      const button = screen.getByRole("button", {
        name: "Cancelar running.mkv",
      });
      fireEvent.click(button);
      await act(() => vi.advanceTimersByTimeAsync(10_000));
      expect(button).toBeDisabled();
      await act(() => vi.advanceTimersByTimeAsync(5_000));
      expect(button).toBeEnabled();
      expect(screen.getByText("Traduzindo")).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });
});
