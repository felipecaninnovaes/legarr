import { type ReactNode, useEffect, useRef } from "react";
import styles from "./AuthPage.module.css";

type Props = { title: string; children: ReactNode };

/** A page outside the *arr frame, for who has not logged in. */
export function AuthPage({ title, children }: Props) {
  const ref = useRef<HTMLElement>(null);
  useEffect(() => {
    document.title = `${title} - legarr`;
    // It replaces the whole screen, so the focus has nowhere else to be.
    ref.current?.querySelector("input")?.focus();
  }, [title]);
  return (
    <main ref={ref} className={styles.page}>
      <p className={styles.brand}>legarr</p>
      <div className={styles.panel}>
        <h1 className={styles.title}>{title}</h1>
        {children}
      </div>
    </main>
  );
}
