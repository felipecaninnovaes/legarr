import { fireEvent, render, screen } from "@testing-library/react";
import { fakeApi } from "../fakeApi";
import { LoginPage } from "./LoginPage";

function open() {
  const onDone = vi.fn();
  render(<LoginPage onDone={onDone} />);
  const username = screen.getByLabelText("Usuário");
  const password = screen.getByLabelText("Senha");
  const send = () => {
    fireEvent.change(username, { target: { value: "ana" } });
    fireEvent.change(password, { target: { value: "typo typo" } });
    fireEvent.click(screen.getByRole("button", { name: "Entrar" }));
  };
  return { onDone, username, password, send };
}

describe("LoginPage", () => {
  it("CA22: says that the login was wrong and keeps the username", async () => {
    fakeApi(() => ({
      status: 401,
      body: { error: "wrong username or password" },
    }));
    const { onDone, username, send } = open();
    send();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Usuário ou senha incorretos.",
    );
    expect(username).toHaveValue("ana");
    expect(onDone).not.toHaveBeenCalled();
  });

  it("CA22: says how long to wait", async () => {
    fakeApi(() => ({
      status: 429,
      headers: { "Retry-After": "42" },
      body: { error: "too many wrong passwords: try again later" },
    }));
    open().send();
    expect(await screen.findByRole("alert")).toHaveTextContent("42 segundos");
  });

  it("works with password managers and the keyboard", () => {
    fakeApi(() => ({}));
    const { username, password } = open();
    expect(username).toHaveAttribute("autocomplete", "username");
    expect(username).toHaveFocus();
    expect(password).toHaveAttribute("autocomplete", "current-password");
    expect(password).toHaveAttribute("type", "password");
  });
});
