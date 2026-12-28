import { type ReactNode, useId } from "react";
import styles from "./Settings.module.css";

type Props = {
  title: string;
  /** How the last action went, announced by screen readers. */
  notice?: string;
  children: ReactNode;
};

export function Section({ title, notice, children }: Props) {
  const id = useId();
  return (
    <section className={styles.section} aria-labelledby={id}>
      <h2 id={id}>{title}</h2>
      {children}
      {/* Always present: screen readers only announce changes inside it. */}
      <div role="status">
        {notice && <p className={styles.notice}>{notice}</p>}
      </div>
    </section>
  );
}
