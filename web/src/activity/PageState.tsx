import type { ReactNode } from "react";
import { ApiError, type JobPage } from "../api";
import { errorMessage } from "../messages";
import styles from "./PageState.module.css";

type Props = {
  data?: JobPage;
  /** Why the last load failed. */
  error?: Error;
  /** How the last action went. */
  action: { error?: string; notice?: string };
  empty: string;
  children: ReactNode;
};

/** Everything a list can be besides a list: loading, empty, failing. */
export function PageState({ data, error, action, empty, children }: Props) {
  if (error instanceof ApiError && error.missing) {
    return (
      <section className={styles.panel}>
        <h2>O legarr ainda não está configurado</h2>
        <p>
          Preencha estas chaves no <code>config.yaml</code> e reinicie o legarr:
        </p>
        <ul>
          {error.missing.map((key) => (
            <li key={key}>
              <code>{key}</code>
            </li>
          ))}
        </ul>
      </section>
    );
  }
  return (
    <>
      {error && (
        <p role="alert" className={styles.warning}>
          {errorMessage(error)}{" "}
          {data
            ? "Os dados abaixo podem estar desatualizados."
            : "Tentando de novo…"}
        </p>
      )}
      {action.error && (
        <p role="alert" className={styles.error}>
          {action.error}
        </p>
      )}
      {/* Always present: screen readers only announce changes inside it. */}
      <div role="status">
        {action.notice && <p className={styles.notice}>{action.notice}</p>}
        {!data && !error && <p className={styles.muted}>Carregando…</p>}
        {data?.total === 0 && <p className={styles.muted}>{empty}</p>}
      </div>
      {data && data.items.length > 0 && children}
    </>
  );
}
