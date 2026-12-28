import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { fakeApi, job, page } from "../fakeApi";
import { HistoryPage } from "./HistoryPage";

const at = "2026-12-28T11:00:00Z";
const done = job({
  id: "d1",
  status: "done",
  path: "/tv/done.mkv",
  finished_at: at,
  source: { language: "eng", kind: "embedded", track: 2 },
  trigger: { instance: "tv", event: "Download", series_id: 1 },
  rescan: { status: "failed", reason: "http_status: 401 Unauthorized" },
});
const failed = job({
  id: "f1",
  status: "failed",
  path: "/tv/failed.mkv",
  finished_at: at,
  reason: "translation_failed: batch 1: HTTP 500",
});

const row = async (name: string) =>
  within((await screen.findByText(name)).closest("tr") as HTMLElement);
const actions = (calls: { method: string; url: string }[]) =>
  calls.filter((c) => c.method !== "GET").map((c) => `${c.method} ${c.url}`);

describe("HistoryPage", () => {
  it("shows how each job ended", async () => {
    fakeApi(() => page([done, failed]));
    render(<HistoryPage />);
    const first = await row("done.mkv");
    expect(first.getByText("Concluído")).toBeInTheDocument();
    expect(first.getByText("inglês")).toBeInTheDocument();
    expect(
      first.getByText("a *arr respondeu 401 Unauthorized"),
    ).toBeInTheDocument();
    expect(first.getByText((_, e) => e?.tagName === "TIME")).toHaveAttribute(
      "datetime",
      at,
    );
    const second = await row("failed.mkv");
    expect(second.getByText("Falhou")).toBeInTheDocument();
    expect(
      second.getByText("O provedor de tradução falhou"),
    ).toBeInTheDocument();
    expect(second.getByText("batch 1: HTTP 500")).toBeInTheDocument();
  });

  it("CA26: only offers to retry what did not end done", async () => {
    const others = (["skipped", "canceled"] as const).map((status) =>
      job({ id: status, status, path: `/tv/${status}.mkv`, finished_at: at }),
    );
    fakeApi(() => page([done, failed, ...others]));
    render(<HistoryPage />);
    await screen.findByText("done.mkv");
    expect(
      screen.queryByRole("button", { name: "Tentar novamente done.mkv" }),
    ).not.toBeInTheDocument();
    for (const name of ["failed.mkv", "skipped.mkv", "canceled.mkv"]) {
      expect(
        screen.getByRole("button", { name: `Tentar novamente ${name}` }),
      ).toBeInTheDocument();
    }
    expect(
      screen.getByRole("button", { name: "Remover done.mkv" }),
    ).toBeInTheDocument();
  });

  it("retries a job and says where it went", async () => {
    const calls = fakeApi(({ method }) =>
      method === "GET"
        ? page([failed])
        : { status: 202, body: job({ path: failed.path }) },
    );
    render(<HistoryPage />);
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Tentar novamente failed.mkv",
      }),
    );
    expect(
      await screen.findByText("failed.mkv voltou para a Fila."),
    ).toBeInTheDocument();
    expect(actions(calls)).toEqual(["POST /api/translations/f1/retry"]);
  });

  it("shows why a retry was refused", async () => {
    fakeApi(({ method }) =>
      method === "GET"
        ? page([failed])
        : { status: 400, body: { error: "invalid path: file not found" } },
    );
    render(<HistoryPage />);
    fireEvent.click(
      await screen.findByRole("button", {
        name: "Tentar novamente failed.mkv",
      }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Caminho recusado: arquivo não encontrado.",
    );
  });

  it("removes a job", async () => {
    let jobs = [done, failed];
    const calls = fakeApi(({ method }) => {
      if (method === "GET") return page(jobs);
      jobs = [failed];
      return { status: 204 };
    });
    render(<HistoryPage />);
    fireEvent.click(
      await screen.findByRole("button", { name: "Remover done.mkv" }),
    );
    await waitFor(() =>
      expect(screen.queryByText("done.mkv")).not.toBeInTheDocument(),
    );
    expect(actions(calls)).toEqual(["DELETE /api/translations/d1"]);
  });

  it("CA26: clears the history only after the confirmation", async () => {
    let jobs = [done, failed];
    const calls = fakeApi(({ method }) => {
      if (method === "GET") return page(jobs);
      jobs = [];
      return { body: { deleted: 2 } };
    });
    render(<HistoryPage />);
    await screen.findByText("done.mkv");
    const clear = screen.getByRole("button", { name: "Limpar histórico" });
    fireEvent.click(clear);
    const dialog = () =>
      within(screen.getByRole("dialog", { name: "Limpar histórico" }));
    expect(
      dialog().getByText(/Vídeos e legendas não são apagados/),
    ).toBeInTheDocument();
    fireEvent.click(dialog().getByRole("button", { name: "Voltar" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(actions(calls)).toEqual([]);

    fireEvent.click(clear);
    fireEvent.click(dialog().getByRole("button", { name: "Limpar" }));
    expect(
      await screen.findByText("O histórico está vazio."),
    ).toBeInTheDocument();
    expect(
      screen.getByText("2 itens removidos do histórico."),
    ).toBeInTheDocument();
    expect(actions(calls)).toEqual(["DELETE /api/translations"]);
    expect(clear).toBeDisabled();
  });

  it("CA27: asks for and shows the second page of 60 jobs", async () => {
    const calls = fakeApi(({ url }) =>
      url.includes("page=2")
        ? page([failed], { page: 2, total: 60 })
        : page([done], { total: 60 }),
    );
    render(<HistoryPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
    expect(await screen.findByText("failed.mkv")).toBeInTheDocument();
    expect(screen.queryByText("done.mkv")).not.toBeInTheDocument();
    expect(screen.getByText("Página 2 de 2 (60 no total)")).toBeInTheDocument();
    expect(calls.at(-1)?.url).toBe(
      "/api/translations?state=finished&page=2&page_size=50",
    );
  });

  it("goes back to the last page when the current one is gone", async () => {
    let total = 51;
    fakeApi(({ method, url }) => {
      if (method === "DELETE") {
        total = 50;
        return { status: 204 };
      }
      if (url.includes("page=1&")) return page([done], { total });
      return page(total > 50 ? [failed] : [], { page: 2, total });
    });
    render(<HistoryPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
    fireEvent.click(
      await screen.findByRole("button", { name: "Remover failed.mkv" }),
    );
    expect(await screen.findByText("done.mkv")).toBeInTheDocument();
  });

  it("CA30: lists the settings that are missing", async () => {
    fakeApi(() => ({
      status: 503,
      body: { error: "x", missing: ["media_roots"] },
    }));
    render(<HistoryPage />);
    expect(await screen.findByText("media_roots")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Limpar histórico" }),
    ).toBeDisabled();
  });

  it("a double click acts once, even if the next row moves under it", async () => {
    let jobs = [done, failed];
    const calls = fakeApi(({ method, url }) => {
      if (method === "GET") return page(jobs);
      jobs = jobs.filter((j) => !url.endsWith(j.id));
      return { status: 204 };
    });
    render(<HistoryPage />);
    const button = await screen.findByRole("button", {
      name: "Remover done.mkv",
    });
    fireEvent.click(button);
    fireEvent.click(button);
    await waitFor(() =>
      expect(screen.queryByText("done.mkv")).not.toBeInTheDocument(),
    );
    const next = screen.getByRole("button", { name: "Remover failed.mkv" });
    fireEvent.click(next);
    expect(actions(calls)).toEqual(["DELETE /api/translations/d1"]);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();

    await waitFor(() => expect(next).toHaveAttribute("aria-disabled", "false"));
    fireEvent.click(next);
    await screen.findByText("O histórico está vazio.");
    expect(actions(calls)).toHaveLength(2);
  });
});
