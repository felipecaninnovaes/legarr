import { type ReactNode, useEffect } from "react";
import styles from "./Page.module.css";

type Props = {
  title: string;
  /** Buttons of the action bar. */
  actions?: ReactNode;
  children: ReactNode;
};

/** A page: the *arr action bar on top and the content below. */
export function Page({ title, actions, children }: Props) {
  useEffect(() => {
    document.title = `${title} - legarr`;
  }, [title]);
  return (
    // Takes the focus when the row that had it is gone (see useAction).
    <main className={styles.page} tabIndex={-1}>
      <div className={styles.bar}>
        <h1 className={styles.title}>{title}</h1>
        <div className={styles.actions}>{actions}</div>
      </div>
      <div className={styles.content}>{children}</div>
    </main>
  );
}
