import { fireEvent, render, screen } from "@testing-library/react";
import { AuthGate } from "../auth/AuthGate";
import { fakeApi } from "../fakeApi";
import { AccountForm } from "./AccountForm";

type Handle = Parameters<typeof fakeApi>[0];

async function open(put: Handle) {
  const calls = fakeApi((call) =>
    call.method === "PUT"
      ? put(call)
      : { body: { state: "authenticated", username: "ana" } },
  );
  render(
    <AuthGate>
      <AccountForm />
    </AuthGate>,
  );
  expect(await screen.findByLabelText("Usuário")).toHaveValue("ana");
  return () => calls.filter((c) => c.method === "PUT").map((c) => c.body);
}

function save(fields: Record<string, string>) {
  for (const [label, value] of Object.entries(fields))
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  fireEvent.click(screen.getByRole("button", { name: "Salvar" }));
}

describe("AccountForm", () => {
  it("changes only what was filled in and says so", async () => {
    const sent = await open(() => ({
      body: { state: "authenticated", username: "bia" },
    }));
    save({ Usuário: "bia", "Senha atual": "correct horse" });
    expect(
      await screen.findByText(/As outras sessões foram encerradas/),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Senha atual")).toHaveValue("");
    save({
      "Nova senha": "battery staple",
      "Confirme a nova senha": "battery staple",
      "Senha atual": "correct horse",
    });
    await vi.waitFor(() =>
      expect(sent()).toEqual([
        { current_password: "correct horse", username: "bia" },
        { current_password: "correct horse", password: "battery staple" },
      ]),
    );
    expect(
      await screen.findByText(/As outras sessões foram encerradas/),
    ).toBeInTheDocument();
  });

  it("a wrong current password is an error, not the end of the session", async () => {
    await open(() => ({
      status: 403,
      body: { error: "wrong current password" },
    }));
    save({ Usuário: "bia", "Senha atual": "typo" });
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "A senha atual está incorreta.",
    );
    expect(screen.getByLabelText("Usuário")).toHaveValue("bia");
  });

  it.each([
    ["As senhas não são iguais.", { "Nova senha": "battery staple" }],
    ["Mude o usuário ou a senha", { Usuário: "ana" }],
  ])("does not send: %s", async (message, fields) => {
    const sent = await open(() => ({}));
    save({ ...fields, "Senha atual": "correct horse" });
    expect(await screen.findByRole("alert")).toHaveTextContent(message);
    expect(sent()).toEqual([]);
  });

  it("works with password managers", async () => {
    await open(() => ({}));
    for (const [label, autocomplete] of [
      ["Usuário", "username"],
      ["Nova senha", "new-password"],
      ["Confirme a nova senha", "new-password"],
      ["Senha atual", "current-password"],
    ])
      expect(screen.getByLabelText(label)).toHaveAttribute(
        "autocomplete",
        autocomplete,
      );
  });
});
