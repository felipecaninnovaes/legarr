import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { fakeApi } from "../fakeApi";
import { SetupPage } from "./SetupPage";

function open() {
  const onDone = vi.fn();
  render(<SetupPage onDone={onDone} />);
  const send = (password: string, again: string) => {
    for (const [label, value] of [
      ["Usuário", "ana"],
      ["Senha", password],
      ["Confirme a senha", again],
    ])
      fireEvent.change(screen.getByLabelText(label), { target: { value } });
    fireEvent.click(screen.getByRole("button", { name: "Criar conta" }));
  };
  return { onDone, send };
}

describe("SetupPage", () => {
  it("CA20: creates the account and enters", async () => {
    const status = { state: "authenticated", username: "ana" };
    const calls = fakeApi(() => ({ status: 201, body: status }));
    const { onDone, send } = open();
    send("correct horse", "correct horse");
    await waitFor(() => expect(onDone).toHaveBeenCalledWith(status));
    expect(calls).toEqual([
      {
        method: "POST",
        url: "/api/auth/setup",
        body: { username: "ana", password: "correct horse" },
      },
    ]);
  });

  it("CA20: does not send passwords that differ", async () => {
    const calls = fakeApi(() => ({}));
    open().send("correct horse", "correct hose");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "As senhas não são iguais.",
    );
    expect(calls).toEqual([]);
  });

  it("CA20: says what to do outside the local network", async () => {
    fakeApi(() => ({
      status: 403,
      body: {
        error: "the account can only be created from the local network",
      },
    }));
    open().send("correct horse", "correct horse");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /só pode ser criada a partir da rede local.*IP do servidor/,
    );
  });

  it("goes to the login if the account exists by now", async () => {
    fakeApi(() => ({
      status: 409,
      body: { error: "an account already exists" },
    }));
    const { onDone, send } = open();
    send("correct horse", "correct horse");
    await waitFor(() =>
      expect(onDone).toHaveBeenCalledWith({ state: "login" }),
    );
  });

  it("works with password managers", () => {
    fakeApi(() => ({}));
    open();
    for (const label of ["Senha", "Confirme a senha"])
      expect(screen.getByLabelText(label)).toHaveAttribute(
        "autocomplete",
        "new-password",
      );
  });
});
