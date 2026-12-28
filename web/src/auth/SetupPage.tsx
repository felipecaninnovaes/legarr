import { useState } from "react";
import { ApiError, type AuthStatus, api } from "../api";
import { Field, FormError } from "../layout/Field";
import { useSubmit } from "../useSubmit";
import { AuthPage } from "./AuthPage";

export const PASSWORDS_DIFFER = "As senhas não são iguais.";

/** The first access: creates the only account. */
export function SetupPage({ onDone }: { onDone: (s: AuthStatus) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const { submit, error, sending } = useSubmit(async () => {
    if (password !== again) return PASSWORDS_DIFFER;
    try {
      onDone(await api.setup(username, password));
    } catch (e) {
      // Someone created it meanwhile, maybe in another tab.
      if (!(e instanceof ApiError && e.status === 409)) throw e;
      onDone({ state: "login" });
    }
    return undefined;
  });
  return (
    <AuthPage title="Criar a conta">
      <p>
        É o primeiro acesso ao legarr. Escolha o usuário e a senha que vão
        protegê-lo.
      </p>
      <form onSubmit={submit}>
        <Field
          label="Usuário"
          name="username"
          autoComplete="username"
          value={username}
          onChange={setUsername}
          required
        />
        <Field
          label="Senha"
          hint="De 8 a 128 caracteres."
          name="password"
          type="password"
          autoComplete="new-password"
          value={password}
          onChange={setPassword}
          required
        />
        <Field
          label="Confirme a senha"
          name="password-again"
          type="password"
          autoComplete="new-password"
          value={again}
          onChange={setAgain}
          required
        />
        <FormError>{error}</FormError>
        <button type="submit" className="primary" disabled={sending}>
          {sending ? "Criando…" : "Criar conta"}
        </button>
      </form>
    </AuthPage>
  );
}
