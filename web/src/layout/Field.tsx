import { type ComponentProps, useId } from "react";
import styles from "./Field.module.css";

type Props = Omit<ComponentProps<"input">, "onChange" | "id"> & {
  label: string;
  hint?: string;
  value: string;
  onChange: (value: string) => void;
};

/** A labeled text input. */
export function Field({ label, hint, onChange, ...input }: Props) {
  const id = useId();
  return (
    <div className={styles.field}>
      <label htmlFor={id}>{label}</label>
      <input
        spellCheck={false}
        autoCapitalize="none"
        {...input}
        id={id}
        className={styles.input}
        onChange={(e) => onChange(e.target.value)}
        aria-describedby={hint && `${id}hint`}
      />
      {hint && (
        <p id={`${id}hint`} className={styles.hint}>
          {hint}
        </p>
      )}
    </div>
  );
}

/** Why a form was refused, announced by screen readers. */
export function FormError({ children }: { children?: string }) {
  if (!children) return null;
  return (
    <p role="alert" className={styles.error}>
      {children}
    </p>
  );
}
