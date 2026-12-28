import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { fakeApi } from "../fakeApi";
import { ApiKey } from "./ApiKey";

const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));

function open() {
  let key = "OLDKEY";
  const calls = fakeApi(({ method }) => {
    if (method === "POST") key = "NEWKEY";
    return { body: { api_key: key } };
  });
  render(<ApiKey />);
  return { calls, field: screen.getByLabelText("Chave") };
}

describe("ApiKey", () => {
  afterEach(() => {
    Reflect.deleteProperty(navigator, "clipboard");
    Reflect.deleteProperty(document, "execCommand");
  });

  it("CA23: starts hidden, and shows and hides the key", async () => {
    const { calls, field } = open();
    expect(field).toHaveDisplayValue(/^•+$/);
    expect(calls).toEqual([]); // not even loaded
    click("Mostrar");
    await waitFor(() => expect(field).toHaveValue("OLDKEY"));
    click("Ocultar");
    expect(field).toHaveDisplayValue(/^•+$/);
  });

  it("CA23: copies the key without showing it", async () => {
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    const { field } = open();
    click("Copiar");
    expect(await screen.findByText("API key copiada.")).toBeInTheDocument();
    expect(writeText).toHaveBeenCalledWith("OLDKEY");
    expect(field).toHaveDisplayValue(/^•+$/);
  });

  it("CA23: copies over plain HTTP, without navigator.clipboard", async () => {
    let copied = "";
    document.execCommand = () => {
      copied = (document.activeElement as HTMLTextAreaElement).value;
      return true;
    };
    open();
    click("Copiar");
    expect(await screen.findByText("API key copiada.")).toBeInTheDocument();
    expect(copied).toBe("OLDKEY");
    expect(document.querySelector("textarea")).toBeNull();
  });

  it("shows the key if the browser does not copy it", async () => {
    document.execCommand = () => false;
    const { field } = open();
    click("Copiar");
    expect(await screen.findByText(/não deixou copiar/)).toBeInTheDocument();
    expect(field).toHaveValue("OLDKEY");
  });

  it("CA23: renews only after asking", async () => {
    const { calls, field } = open();
    click("Mostrar");
    await waitFor(() => expect(field).toHaveValue("OLDKEY"));
    click("Renovar");
    expect(
      screen.getByRole("dialog", { name: "Renovar a API key?" }),
    ).toBeInTheDocument();
    click("Voltar");
    expect(calls.some((c) => c.method === "POST")).toBe(false);
    click("Renovar");
    click("Renovar a chave");
    await waitFor(() => expect(field).toHaveValue("NEWKEY"));
    expect(screen.getByRole("status")).toHaveTextContent("API key renovada.");
  });
});
