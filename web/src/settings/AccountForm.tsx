import { useState } from "react";
import { api } from "../api";
import { useAuth } from "../auth/AuthGate";
import { PASSWORDS_DIFFER } from "../auth/SetupPage";
import { Field, FormError } from "../layout/Field";
import { useSubmit } from "../useSubmit";
import { Section } from "./Section";

/** Changes the username, the password or both. */
export function AccountForm() {
  const auth = useAuth();
  const [username, setUsername] = useState(auth.username);
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [current, setCurrent] = useState("");
  const [notice, setNotice] = useState<string>();
  const { submit, error, sending } = useSubmit(async () => {
    setNotice(undefined);
    if (password !== again) return PASSWORDS_DIFFER;
    if (username === auth.username && !password)
      return "Mude o usuário ou a senha antes de salvar.";
    const status = await api.changeAccount({
      current_password: current,
      ...(username !== auth.username && { username }),
      ...(password && { password }),
    });
    auth.setStatus(status);
    setPassword("");
    setAgain("");
    setCurrent("");
    setNotice("Conta atualizada. As outras sessões foram encerradas.");
    return undefined;
  });
  return (
    <Section title="Usuário e senha" notice={notice}>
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
          label="Nova senha"
          hint="De 8 a 128 caracteres. Deixe em branco para manter a atual."
          name="new-password"
          type="password"
          autoComplete="new-password"
          value={password}
          onChange={setPassword}
        />
        <Field
          label="Confirme a nova senha"
          name="new-password-again"
          type="password"
          autoComplete="new-password"
          value={again}
          onChange={setAgain}
        />
        <Field
          label="Senha atual"
          name="current-password"
          type="password"
          autoComplete="current-password"
          value={current}
          onChange={setCurrent}
          required
        />
        <FormError>{error}</FormError>
        <button type="submit" className="primary" disabled={sending}>
          {sending ? "Salvando…" : "Salvar"}
        </button>
      </form>
    </Section>
  );
}
