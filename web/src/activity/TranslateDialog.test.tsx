import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { fakeApi, job, page } from "../fakeApi";
import { QueuePage } from "./QueuePage";

const open = async () => {
  render(<QueuePage />);
  await screen.findByText("Nenhuma tradução na fila.");
  fireEvent.click(screen.getByRole("button", { name: "Traduzir vídeo" }));
  return screen.getByRole("textbox", { name: "Caminho do vídeo" });
};
const type = (input: HTMLElement, value: string) =>
  fireEvent.change(input, { target: { value } });
const submit = () =>
  fireEvent.click(screen.getByRole("button", { name: "Traduzir" }));

describe("TranslateDialog", () => {
  it("CA28: shows why the path was refused and keeps what was typed", async () => {
    const calls = fakeApi(({ method }) =>
      method === "GET"
        ? page([])
        : { status: 400, body: { error: "invalid path: file not found" } },
    );
    const input = await open();
    type(input, "/tv/typo.mkv");
    submit();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Caminho recusado: arquivo não encontrado.",
    );
    expect(
      screen.getByRole("dialog", { name: "Traduzir vídeo" }),
    ).toBeInTheDocument();
    expect(input).toHaveValue("/tv/typo.mkv");
    expect(input).toBeInvalid();
    expect(input).toHaveAccessibleDescription(/arquivo não encontrado/);
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({
      path: "/tv/typo.mkv",
    });
  });

  it("shows a message it does not know as the API sent it", async () => {
    fakeApi(({ method }) =>
      method === "GET"
        ? page([])
        : { status: 400, body: { error: "something new" } },
    );
    type(await open(), "/x.mkv");
    submit();
    expect(await screen.findByRole("alert")).toHaveTextContent("something new");
  });

  it("CA28: an accepted path closes the form and shows up in the queue", async () => {
    let jobs: ReturnType<typeof job>[] = [];
    fakeApi(({ method }) => {
      if (method === "GET") return page(jobs);
      jobs = [job({ path: "/tv/new.mkv" })];
      return { status: 202, body: jobs[0] };
    });
    type(await open(), "/tv/new.mkv");
    submit();
    expect(await screen.findByText("new.mkv")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Traduzir vídeo" }));
    expect(screen.getByRole("textbox")).toHaveValue("");
  });

  it("sends one request however often it is submitted", async () => {
    const calls = fakeApi(({ method }) =>
      method === "GET" ? page([]) : new Promise(() => {}),
    );
    const input = await open();
    type(input, "/tv/a.mkv");
    const form = input.closest("form") as HTMLFormElement;
    act(() => {
      fireEvent.submit(form); // Enter twice, before the button is disabled
      fireEvent.submit(form);
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Enviando…" })).toBeDisabled(),
    );
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
  });

  it("says in Portuguese that legarr is not configured", async () => {
    fakeApi(({ method }) =>
      method === "GET"
        ? page([])
        : {
            status: 503,
            body: {
              error:
                "legarr is not configured: fill in the missing settings in config.yaml and restart",
              missing: ["media_roots"],
            },
          },
    );
    type(await open(), "/x.mkv");
    submit();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "O legarr ainda não está configurado. Complete o config.yaml e reinicie.",
    );
  });

  it("closes without sending", async () => {
    const calls = fakeApi(() => page([]));
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Fechar" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(calls.every((c) => c.method === "GET")).toBe(true);
  });
});
