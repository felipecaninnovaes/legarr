import { fireEvent, render, screen } from "@testing-library/react";
import { AuthGate } from "../auth/AuthGate";
import { fakeApi } from "../fakeApi";
import { Sessions } from "./Sessions";

const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));

async function open(logoutAll: { status: number; body?: unknown }) {
  const calls = fakeApi(({ method }) =>
    method === "POST"
      ? logoutAll
      : { body: { state: "authenticated", username: "ana" } },
  );
  render(
    <AuthGate>
      <Sessions />
    </AuthGate>,
  );
  await screen.findByRole("heading", { name: "Sessões" });
  click("Sair de todos os dispositivos");
  return calls;
}

describe("Sessions", () => {
  it("CA23: ends every session only after asking", async () => {
    const calls = await open({ status: 204 });
    click("Voltar");
    expect(calls.some((c) => c.method === "POST")).toBe(false);
    click("Sair de todos os dispositivos");
    click("Sair de todos");
    expect(
      await screen.findByRole("heading", { name: "Entrar" }),
    ).toBeInTheDocument();
    expect(calls).toContainEqual({
      method: "POST",
      url: "/api/auth/logout-all",
    });
  });

  it("stays in and says why if it fails", async () => {
    await open({ status: 500, body: { error: "could not log out" } });
    click("Sair de todos");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "O legarr não conseguiu concluir a ação.",
    );
  });
});
