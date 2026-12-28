import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { App } from "./App";
import { fakeApi } from "./fakeApi";

function open(path: string) {
  window.history.replaceState(null, "", path);
  fakeApi(() => new Promise(() => {})); // the lists have their own tests
  render(<App />);
}

const heading = (name: string) =>
  screen.getByRole("heading", { level: 1, name });

describe("App", () => {
  it("CA23: / leads to the queue", () => {
    open("/");
    expect(heading("Fila")).toBeInTheDocument();
    expect(window.location.pathname).toBe("/activity/queue");
  });

  it("CA23: opens /activity/history directly", () => {
    open("/activity/history");
    expect(heading("Histórico")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Histórico" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("link", { name: "Fila" })).not.toHaveAttribute(
      "aria-current",
    );
    expect(document.title).toBe("Histórico - legarr");
  });

  it("accepts a trailing slash", () => {
    open("/activity/history/");
    expect(heading("Histórico")).toBeInTheDocument();
  });

  it("navigates without reloading, and the back button works", async () => {
    open("/activity/queue");
    fireEvent.click(screen.getByRole("link", { name: "Histórico" }));
    expect(heading("Histórico")).toBeInTheDocument();
    expect(window.location.pathname).toBe("/activity/history");
    act(() => window.history.back());
    await waitFor(() => expect(heading("Fila")).toBeInTheDocument());
  });

  it("leaves clicks that open a new tab to the browser", () => {
    open("/activity/queue");
    const link = screen.getByRole("link", { name: "Histórico" });
    // jsdom cannot navigate; the listener only stops it from complaining.
    const stop = (e: Event) => e.preventDefault();
    window.addEventListener("click", stop);
    fireEvent.click(link, { ctrlKey: true });
    window.removeEventListener("click", stop);
    expect(heading("Fila")).toBeInTheDocument();
  });

  it("shows a page for unknown addresses", () => {
    open("/nope");
    expect(heading("Página não encontrada")).toBeInTheDocument();
  });
});
