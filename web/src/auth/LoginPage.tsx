import { useState } from "react";
import { type AuthStatus, api } from "../api";
import { Field, FormError } from "../layout/Field";
import { useSubmit } from "../useSubmit";
import { AuthPage } from "./AuthPage";

export function LoginPage({ onDone }: { onDone: (s: AuthStatus) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const { submit, error, sending } = useSubmit(async () => {
    onDone(await api.login(username, password));
    return undefined;
  });
  return (
    <AuthPage title="Entrar">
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
          name="password"
          type="password"
          autoComplete="current-password"
          value={password}
          onChange={setPassword}
          required
        />
        <FormError>{error}</FormError>
        <button type="submit" className="primary" disabled={sending}>
          {sending ? "Entrando…" : "Entrar"}
        </button>
      </form>
    </AuthPage>
  );
}
