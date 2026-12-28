import { useState } from "react";
import { api } from "../api";
import { useAuth } from "../auth/AuthGate";
import { ConfirmDialog } from "../layout/ConfirmDialog";
import { FormError } from "../layout/Field";
import { errorMessage } from "../messages";
import { Section } from "./Section";

export function Sessions() {
  const { setStatus } = useAuth();
  const [asking, setAsking] = useState(false);
  const [error, setError] = useState<string>();
  async function logoutAll() {
    setError(undefined);
    try {
      await api.logoutAll();
      setStatus({ state: "login" });
    } catch (e) {
      setError(errorMessage(e));
    }
  }
  return (
    <Section title="Sessões">
      <p>
        Encerre todas as sessões se usou o legarr em um aparelho que não é seu.
      </p>
      <FormError>{error}</FormError>
      <button type="button" className="danger" onClick={() => setAsking(true)}>
        Sair de todos os dispositivos
      </button>
      <ConfirmDialog
        title="Sair de todos os dispositivos?"
        open={asking}
        confirmLabel="Sair de todos"
        onConfirm={logoutAll}
        onClose={() => setAsking(false)}
      >
        <p>
          Todas as sessões terminam, inclusive esta, e será preciso entrar de
          novo. A API key continua valendo.
        </p>
      </ConfirmDialog>
    </Section>
  );
}
