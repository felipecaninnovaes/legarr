import type { ReactNode } from "react";
import type { Job, Status } from "../api";
import styles from "./JobTable.module.css";

export type Column = {
  header: string;
  cell: (job: Job) => ReactNode;
};

type Props = { caption: string; jobs: Job[]; columns: Column[] };

export function JobTable({ caption, jobs, columns }: Props) {
  return (
    <div className={styles.scroll}>
      <table className={styles.table}>
        <caption className={styles.caption}>{caption}</caption>
        <thead>
          <tr>
            {columns.map((c) => (
              <th key={c.header} scope="col">
                {c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {jobs.map((job) => (
            <tr key={job.id}>
              {columns.map((c) => (
                <td key={c.header}>{c.cell(job)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function fileName(job: Job): string {
  return job.path.slice(job.path.lastIndexOf("/") + 1);
}

export function Video({ job }: { job: Job }) {
  const name = fileName(job);
  return (
    <div className={styles.video}>
      <div>{name}</div>
      <div className={styles.folder}>{job.path.slice(0, -name.length)}</div>
    </div>
  );
}

const statuses: Record<Status, string> = {
  queued: "Na fila",
  running: "Traduzindo",
  done: "Concluído",
  skipped: "Pulado",
  failed: "Falhou",
  canceled: "Cancelado",
};

export function StatusLabel({
  status,
  text,
}: {
  status: Status;
  text?: string;
}) {
  return (
    <span className={styles.status} data-status={status}>
      {text ?? statuses[status] ?? status}
    </span>
  );
}

const short = new Intl.DateTimeFormat("pt-BR", {
  dateStyle: "short",
  timeStyle: "short",
});

export function DateTime({ value }: { value: string }) {
  return (
    <time dateTime={value} className={styles.date}>
      {short.format(new Date(value))}
    </time>
  );
}

type JobButtonProps = {
  job: Job;
  label: string;
  onClick: () => void;
  /** An action is under way; the button keeps the focus but does nothing. */
  busy: boolean;
  disabled?: boolean;
};

/** A button for one job, whose accessible name says which. */
export function JobButton({
  job,
  label,
  onClick,
  busy,
  disabled,
}: JobButtonProps) {
  return (
    <button
      type="button"
      className={styles.button}
      aria-label={`${label} ${fileName(job)}`}
      aria-disabled={busy}
      onClick={onClick}
      disabled={disabled}
    >
      {label}
    </button>
  );
}
