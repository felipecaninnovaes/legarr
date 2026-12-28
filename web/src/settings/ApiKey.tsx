import { useState } from "react";
import { api } from "../api";
import { ConfirmDialog } from "../layout/ConfirmDialog";
import { Field, FormError } from "../layout/Field";
import { errorMessage } from "../messages";
import { copyText } from "./copyText";
import { Section } from "./Section";
import styles from "./Settings.module.css";

/** Shows, copies and renews the API key. It is only loaded when needed. */
export function ApiKey() {
  const [key, setKey] = useState<string>(); // undefined while hidden
  const [error, setError] = useState<string>();
  const [notice, setNotice] = useState<string>();
  const [renewing, setRenewing] = useState(false);

  async function run(action: () => Promise<string | undefined>) {
    setError(undefined);
    setNotice(undefined);
    try {
      setNotice(await action());
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  const load = async () => (await api.apiKey()).api_key;

  const show = () =>
    run(async () => {
      setKey(await load());
      return undefined;
    });

  const copy = () =>
    run(async () => {
      const value = await load(); // it may have been renewed elsewhere
      if (await copyText(value)) return "API key copiada.";
      setKey(value);
      return "O navegador não deixou copiar. Selecione a chave acima.";
    });

  const renew = () =>
    run(async () => {
      const { api_key } = await api.renewApiKey();
      if (key !== undefined) setKey(api_key);
      return "API key renovada. Atualize os scripts que usavam a antiga.";
    });

  return (
    <Section title="API key" notice={notice}>
      <Field
        label="Chave"
        hint="Para scripts, no cabeçalho X-Api-Key. Só dá acesso às traduções."
        type="text"
        readOnly
        autoComplete="off"
        value={key ?? "•".repeat(26)}
        onChange={() => {}}
      />
      <FormError>{error}</FormError>
      <div className={styles.buttons}>
        <button
          type="button"
          onClick={key === undefined ? show : () => setKey(undefined)}
        >
          {key === undefined ? "Mostrar" : "Ocultar"}
        </button>
        <button type="button" onClick={copy}>
          Copiar
        </button>
        <button type="button" onClick={() => setRenewing(true)}>
          Renovar
        </button>
      </div>
      <ConfirmDialog
        title="Renovar a API key?"
        open={renewing}
        confirmLabel="Renovar a chave"
        onConfirm={renew}
        onClose={() => setRenewing(false)}
      >
        <p>
          A chave atual deixa de valer na hora. Os scripts que a usam param de
          funcionar até receberem a nova.
        </p>
      </ConfirmDialog>
    </Section>
  );
}
